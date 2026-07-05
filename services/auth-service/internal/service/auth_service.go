package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/auth-service/internal/models"
	"github.com/karan-khatri/chat-app/auth-service/internal/repository"
	"github.com/karan-khatri/chat-app/auth-service/pkg/email"
	"github.com/karan-khatri/chat-app/auth-service/pkg/mqtt"
	sharedjwt "github.com/karan-khatri/chat-app/shared/pkg/jwt"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var _ AuthService = (*authService)(nil)

type AuthService interface {
	Register(emailAddr, password string) (*models.User, error)
	Login(emailAddr, password string) (string, string, *models.User, error)
	RefreshToken(refreshToken string) (accessToken, newRefreshToken string, err error)
	Logout(refreshToken string) error
	VerifyEmail(token string) error
	ResendVerification(emailAddr string) error
	ForgotPassword(emailAddr string) error
	ResetPassword(token, newPassword string) error
	ValidateToken(tokenString string) (*models.User, error)
	GetUserByID(userID uuid.UUID) (*models.User, error)
}

type authService struct {
	repo        repository.AuthRepository
	jwtSecret   string
	mqttClient  *mqtt.MQTTClient
	emailSender email.Sender
	redis       *redis.Client
	db          *gorm.DB
	logger      *logrus.Logger
}

func NewAuthService(repo repository.AuthRepository, jwtSecret string, mqttClient *mqtt.MQTTClient, emailSender email.Sender, redisClient *redis.Client, db *gorm.DB, logger *logrus.Logger) AuthService {
	return &authService{
		repo:        repo,
		jwtSecret:   jwtSecret,
		mqttClient:  mqttClient,
		emailSender: emailSender,
		redis:       redisClient,
		db:          db,
		logger:      logger,
	}
}

func (s *authService) Register(emailAddr, password string) (*models.User, error) {
	_, err := s.repo.GetUserByEmail(emailAddr)
	if err == nil {
		return nil, ErrUserAlreadyExists
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	user := &models.User{
		Email:        emailAddr,
		PasswordHash: string(hashedPassword),
		IsActive:     true,
		IsVerified:   false,
	}

	// Both writes must succeed or both roll back — a user without a verification
	// token can never complete registration.
	token := uuid.New().String()
	verificationToken := &models.VerificationToken{
		Token:     token,
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.CreateUser(user); err != nil {
			return err
		}
		verificationToken.UserID = user.ID
		return txRepo.CreateVerificationToken(verificationToken)
	}); err != nil {
		return nil, err
	}

	// Email is best-effort: user can resend via /resend-verification if it fails.
	if err := s.emailSender.SendVerification(user.Email, token); err != nil {
		// Log but do not surface — verification email is non-blocking.
		_ = err
	}

	if err := s.mqttClient.PublishEvent("auth/user/registered", map[string]interface{}{
		"user_id":   user.ID.String(),
		"email":     user.Email,
		"timestamp": time.Now().Unix(),
	}); err != nil {
		s.logger.WithError(err).Warn("Failed to publish auth/user/registered event")
	}

	return user, nil
}

func (s *authService) Login(emailAddr, password string) (string, string, *models.User, error) {
	user, err := s.repo.GetUserByEmail(emailAddr)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", nil, errors.New("invalid credentials")
		}
		return "", "", nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", "", nil, errors.New("invalid credentials")
	}

	if !user.IsVerified {
		return "", "", nil, ErrEmailNotVerified
	}

	accessToken, err := s.generateAccessToken(user)
	if err != nil {
		return "", "", nil, err
	}

	refreshToken, err := s.generateRefreshToken(user)
	if err != nil {
		return "", "", nil, err
	}

	if err := s.mqttClient.PublishEvent("auth/user/login", map[string]interface{}{
		"user_id": user.ID.String(),
		"email":   user.Email,
	}); err != nil {
		s.logger.WithError(err).Warn("Failed to publish auth/user/login event")
	}

	return accessToken, refreshToken, user, nil
}

func (s *authService) RefreshToken(refreshToken string) (string, string, error) {
	rt, err := s.repo.GetRefreshToken(refreshToken)
	if err != nil {
		return "", "", errors.New("invalid refresh token")
	}

	if time.Now().After(rt.ExpiresAt) {
		if err := s.repo.DeleteRefreshToken(refreshToken); err != nil {
			s.logger.WithError(err).Warn("Failed to delete expired refresh token")
		}
		return "", "", errors.New("refresh token expired")
	}

	user, err := s.repo.GetUserByID(rt.UserID)
	if err != nil {
		return "", "", err
	}

	accessToken, err := s.generateAccessToken(user)
	if err != nil {
		return "", "", err
	}

	// Atomically delete the old token and insert the new one.
	// Use tx directly (not txRepo) to access RowsAffected and detect a concurrent
	// caller that already consumed this token (the rotation race condition).
	var newRefreshToken string
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("token = ?", refreshToken).Delete(&models.RefreshToken{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrInvalidRefreshToken
		}
		tokenString := uuid.New().String()
		newRT := &models.RefreshToken{
			UserID:    user.ID,
			Token:     tokenString,
			ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
		}
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.CreateRefreshToken(newRT); err != nil {
			return err
		}
		newRefreshToken = tokenString
		return nil
	}); err != nil {
		return "", "", err
	}

	return accessToken, newRefreshToken, nil
}

func (s *authService) Logout(refreshToken string) error {
	if s.redis != nil {
		if rt, err := s.repo.GetRefreshToken(refreshToken); err == nil {
			key := fmt.Sprintf("auth:logout:%s", rt.UserID)
			if cmd := s.redis.Set(context.Background(), key, strconv.FormatInt(time.Now().Unix(), 10), 15*time.Minute); cmd.Err() != nil {
				s.logger.WithError(cmd.Err()).Warn("Failed to write token blacklist entry to Redis — token remains valid until expiry")
			}
		}
	}
	return s.repo.DeleteRefreshToken(refreshToken)
}

func (s *authService) generateAccessToken(user *models.User) (string, error) {
	return sharedjwt.GenerateAccessToken(user.ID.String(), user.Email, s.jwtSecret)
}

func (s *authService) generateRefreshToken(user *models.User) (string, error) {
	tokenString := uuid.New().String()

	refreshToken := &models.RefreshToken{
		UserID:    user.ID,
		Token:     tokenString,
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
	}

	if err := s.repo.CreateRefreshToken(refreshToken); err != nil {
		return "", err
	}

	return tokenString, nil
}

// Wrap both writes in a transaction: user cannot be marked verified without the token being consumed.
func (s *authService) VerifyEmail(token string) error {
	verificationToken, err := s.repo.GetVerificationToken(token)
	if err != nil {
		return errors.New("invalid verification token")
	}

	if time.Now().After(verificationToken.ExpiresAt) {
		if err := s.repo.DeleteVerificationToken(token); err != nil {
			s.logger.WithError(err).Warn("Failed to delete expired verification token")
		}
		return errors.New("verification token expired")
	}

	user, err := s.repo.GetUserByID(verificationToken.UserID)
	if err != nil {
		return err
	}

	user.IsVerified = true

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.UpdateUser(user); err != nil {
			return err
		}
		return txRepo.DeleteVerificationToken(token)
	}); err != nil {
		return err
	}

	if err := s.mqttClient.PublishEvent("auth/user/verified", map[string]interface{}{
		"user_id":   user.ID.String(),
		"email":     user.Email,
		"timestamp": time.Now().Unix(),
	}); err != nil {
		s.logger.WithError(err).Warn("Failed to publish auth/user/verified event")
	}

	return nil
}

func (s *authService) ResendVerification(emailAddr string) error {
	user, err := s.repo.GetUserByEmail(emailAddr)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("user not found")
		}
		return err
	}

	if user.IsVerified {
		return errors.New("user already verified")
	}

	// Purge any existing tokens so only the newest one is valid.
	if err := s.repo.DeleteUserVerificationTokens(user.ID); err != nil {
		s.logger.WithError(err).Warn("Failed to purge existing verification tokens")
	}

	token := uuid.New().String()
	verificationToken := &models.VerificationToken{
		UserID:    user.ID,
		Token:     token,
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}

	if err := s.repo.CreateVerificationToken(verificationToken); err != nil {
		return err
	}

	return s.emailSender.SendVerification(user.Email, token)
}

func (s *authService) ForgotPassword(emailAddr string) error {
	user, err := s.repo.GetUserByEmail(emailAddr)
	if err != nil {
		// Don't reveal if user exists
		return nil
	}

	token := uuid.New().String()
	resetToken := &models.PasswordResetToken{
		UserID:    user.ID,
		Token:     token,
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}

	if err := s.repo.CreatePasswordResetToken(resetToken); err != nil {
		return err
	}

	// Non-fatal: log if email fails but don't expose the error
	_ = s.emailSender.SendPasswordReset(user.Email, token)
	return nil
}

func (s *authService) ResetPassword(token, newPassword string) error {
	resetToken, err := s.repo.GetPasswordResetToken(token)
	if err != nil {
		return errors.New("invalid reset token")
	}

	if time.Now().After(resetToken.ExpiresAt) {
		if err := s.repo.DeletePasswordResetToken(token); err != nil {
			s.logger.WithError(err).Warn("Failed to delete expired password reset token")
		}
		return errors.New("reset token expired")
	}

	user, err := s.repo.GetUserByID(resetToken.UserID)
	if err != nil {
		return err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	user.PasswordHash = string(hashedPassword)

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.UpdateUser(user); err != nil {
			return err
		}
		if err := txRepo.DeletePasswordResetToken(token); err != nil {
			return err
		}
		return txRepo.DeleteUserRefreshTokens(user.ID)
	}); err != nil {
		return err
	}

	if err := s.mqttClient.PublishEvent("auth/password/reset_completed", map[string]interface{}{
		"user_id":   user.ID.String(),
		"email":     user.Email,
		"timestamp": time.Now().Unix(),
	}); err != nil {
		s.logger.WithError(err).Warn("Failed to publish auth/password/reset_completed event")
	}

	return nil
}

func (s *authService) ValidateToken(tokenString string) (*models.User, error) {
	claims, err := sharedjwt.Parse(tokenString, s.jwtSecret)
	if err != nil {
		return nil, errors.New("invalid token")
	}

	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, errors.New("invalid user ID in token")
	}

	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("user not found")
		}
		return nil, err
	}

	if !user.IsActive {
		return nil, errors.New("user account is disabled")
	}

	return user, nil
}

func (s *authService) GetUserByID(userID uuid.UUID) (*models.User, error) {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("user not found")
		}
		return nil, err
	}
	return user, nil
}
