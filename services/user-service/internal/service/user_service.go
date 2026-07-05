package service

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/models"
	"github.com/karan-khatri/chat-app/user-service/internal/repository"
	"gorm.io/gorm"
)

// isUniqueViolation reports whether err is a Postgres unique-constraint violation.
// It uses string matching since github.com/lib/pq is not a direct dependency.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

// UserService handles user profile business logic
type UserService interface {
	CreateProfile(userID uuid.UUID, username, firstName, lastName, phone, bio string, dateOfBirth *time.Time) (*models.UserProfile, error)
	GetProfile(userID uuid.UUID) (*models.UserProfile, error)
	GetProfileByUsername(username string) (*models.UserProfile, error)
	UpdateProfile(userID uuid.UUID, updates map[string]interface{}) (*models.UserProfile, error)
	DeleteProfile(userID uuid.UUID) error
	UpdateLastSeen(userID uuid.UUID) error
	SearchProfiles(query string, limit int) ([]*models.UserProfile, error)
}

type userService struct {
	repo repository.UserRepository
}

// NewUserService creates a new user service
func NewUserService(repo repository.UserRepository) UserService {
	return &userService{
		repo: repo,
	}
}

func (s *userService) CreateProfile(userID uuid.UUID, username, firstName, lastName, phone, bio string, dateOfBirth *time.Time) (*models.UserProfile, error) {
	// Check if profile already exists
	_, err := s.repo.GetProfileByUserID(userID)
	if err == nil {
		return nil, errors.New("profile already exists for this user")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// Check if username is taken
	_, err = s.repo.GetProfileByUsername(username)
	if err == nil {
		return nil, errors.New("username already taken")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// Validate username format (alphanumeric, 3-30 chars)
	if len(username) < 3 || len(username) > 30 {
		return nil, errors.New("username must be between 3 and 30 characters")
	}

	// Validate names
	if len(firstName) < 2 || len(firstName) > 50 {
		return nil, errors.New("first name must be between 2 and 50 characters")
	}
	if len(lastName) < 2 || len(lastName) > 50 {
		return nil, errors.New("last name must be between 2 and 50 characters")
	}

	// Validate bio length
	if len(bio) > 500 {
		return nil, errors.New("bio must be less than 500 characters")
	}

	// Validate age if DOB provided
	if dateOfBirth != nil {
		age := time.Now().Year() - dateOfBirth.Year()
		if age < 13 {
			return nil, errors.New("you must be at least 13 years old")
		}
	}

	profile := &models.UserProfile{
		UserID:      userID,
		Username:    username,
		FirstName:   firstName,
		LastName:    lastName,
		Phone:       phone,
		DateOfBirth: dateOfBirth,
		Bio:         bio,
	}

	if err := s.repo.CreateProfile(profile); err != nil {
		return nil, err
	}

	return profile, nil
}

func (s *userService) GetProfile(userID uuid.UUID) (*models.UserProfile, error) {
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("profile not found")
		}
		return nil, err
	}
	return profile, nil
}

func (s *userService) GetProfileByUsername(username string) (*models.UserProfile, error) {
	profile, err := s.repo.GetProfileByUsername(username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("profile not found")
		}
		return nil, err
	}
	return profile, nil
}

func (s *userService) UpdateProfile(userID uuid.UUID, updates map[string]interface{}) (*models.UserProfile, error) {
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("profile not found")
		}
		return nil, err
	}

	// Update allowed fields
	if username, ok := updates["username"].(string); ok && username != "" {
		if len(username) < 3 || len(username) > 30 {
			return nil, errors.New("username must be between 3 and 30 characters")
		}
		// Check if username is taken by another user
		existingProfile, err := s.repo.GetProfileByUsername(username)
		if err == nil && existingProfile.UserID != userID {
			return nil, errors.New("username already taken")
		}
		profile.Username = username
	}

	if firstName, ok := updates["first_name"].(string); ok && firstName != "" {
		if len(firstName) < 2 || len(firstName) > 50 {
			return nil, errors.New("first name must be between 2 and 50 characters")
		}
		profile.FirstName = firstName
	}

	if lastName, ok := updates["last_name"].(string); ok && lastName != "" {
		if len(lastName) < 2 || len(lastName) > 50 {
			return nil, errors.New("last name must be between 2 and 50 characters")
		}
		profile.LastName = lastName
	}

	if phone, ok := updates["phone"].(string); ok {
		profile.Phone = phone
	}

	if bio, ok := updates["bio"].(string); ok {
		if len(bio) > 500 {
			return nil, errors.New("bio must be less than 500 characters")
		}
		profile.Bio = bio
	}

	if avatarURL, ok := updates["avatar_url"].(string); ok {
		profile.AvatarURL = avatarURL
	}

	if dobStr, ok := updates["date_of_birth"].(string); ok && dobStr != "" {
		parsedDOB, err := time.Parse("2006-01-02", dobStr)
		if err != nil {
			return nil, errors.New("invalid date_of_birth format, use YYYY-MM-DD")
		}
		age := time.Now().Year() - parsedDOB.Year()
		if age < 13 {
			return nil, errors.New("you must be at least 13 years old")
		}
		profile.DateOfBirth = &parsedDOB
	}

	if err := s.repo.UpdateProfile(profile); err != nil {
		if isUniqueViolation(err) {
			return nil, errors.New("username already taken")
		}
		return nil, err
	}

	return profile, nil
}

func (s *userService) DeleteProfile(userID uuid.UUID) error {
	return s.repo.DeleteProfile(userID)
}

func (s *userService) UpdateLastSeen(userID uuid.UUID) error {
	return s.repo.UpdateLastSeen(userID)
}

func (s *userService) SearchProfiles(query string, limit int) ([]*models.UserProfile, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	return s.repo.SearchProfiles(query, limit)
}

