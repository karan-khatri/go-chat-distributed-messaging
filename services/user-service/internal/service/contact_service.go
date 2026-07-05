package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/models"
	"github.com/karan-khatri/chat-app/user-service/internal/repository"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)


// ContactService handles contact business logic
type ContactService interface {
	SendContactRequest(userID, contactID uuid.UUID) error
	AcceptContactRequest(userID, requestorID uuid.UUID) error
	RejectContactRequest(userID, requestorID uuid.UUID) error
	RemoveContact(userID, contactID uuid.UUID) error
	BlockUser(userID, contactID uuid.UUID) error
	UnblockUser(userID, contactID uuid.UUID) error
	GetContacts(userID uuid.UUID) ([]models.Contact, error)
	GetBlockedUsers(userID uuid.UUID) ([]models.Contact, error)
	GetPendingRequests(userID uuid.UUID) ([]models.Contact, error)
	GetSentRequests(userID uuid.UUID) ([]models.Contact, error)
	IsContact(userID, contactID uuid.UUID) (bool, error)
	IsBlocked(userID, contactID uuid.UUID) (bool, error)
}

type contactService struct {
	repo        repository.ContactRepository
	userRepo    repository.UserRepository
	mqttClient  MQTTPublisher
	redisClient *redis.Client
	ctx         context.Context
	db          *gorm.DB
	logger      *logrus.Logger
}

// MQTTPublisher interface for publishing events
type MQTTPublisher interface {
	PublishEvent(topic string, payload interface{}) error
}

// NewContactService creates a new contact service
func NewContactService(repo repository.ContactRepository, userRepo repository.UserRepository, mqttClient MQTTPublisher, redisClient *redis.Client, db *gorm.DB, logger *logrus.Logger) ContactService {
	return &contactService{
		repo:        repo,
		userRepo:    userRepo,
		mqttClient:  mqttClient,
		redisClient: redisClient,
		ctx:         context.Background(),
		db:          db,
		logger:      logger,
	}
}

// SendContactRequest sends a contact request
func (s *contactService) SendContactRequest(userID, contactID uuid.UUID) error {
	// Can't add yourself
	if userID == contactID {
		return errors.New("cannot add yourself as a contact")
	}

	// Check if contact user exists
	_, err := s.userRepo.GetProfileByID(contactID)
	if err != nil {
		return errors.New("user not found")
	}

	// Check if already blocked
	blocked, _ := s.repo.IsBlocked(contactID, userID)
	if blocked {
		return errors.New("you are blocked by this user")
	}

	// Check if contact already exists
	existing, err := s.repo.GetContact(userID, contactID)
	if err == nil {
		if existing.Status == models.ContactStatusAccepted {
			return errors.New("already in your contacts")
		}
		if existing.Status == models.ContactStatusPending {
			return errors.New("contact request already sent")
		}
		if existing.Status == models.ContactStatusBlocked {
			return errors.New("you have blocked this user")
		}
	}

	// Check if there's a reverse request (they sent you a request)
	reverseRequest, err := s.repo.GetContact(contactID, userID)
	if err == nil && reverseRequest.Status == models.ContactStatusPending {
		return s.acceptBothWays(userID, contactID)
	}

	// Create new contact request
	contact := &models.Contact{
		UserID:    userID,
		ContactID: contactID,
		Status:    models.ContactStatusPending,
	}

	if err := s.repo.CreateContact(contact); err != nil {
		if isUniqueViolation(err) {
			return errors.New("contact request already exists")
		}
		return err
	}

	// Publish MQTT event
	s.publishEvent("user/contact/requested", map[string]interface{}{
		"user_id":    userID,
		"contact_id": contactID,
	})

	return nil
}

// acceptBothWays atomically marks an existing request as accepted and creates
// the reverse contact row. Called from both AcceptContactRequest and the
// auto-accept path in SendContactRequest.
func (s *contactService) acceptBothWays(acceptorID, requestorID uuid.UUID) error {
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.UpdateContactStatus(requestorID, acceptorID, models.ContactStatusAccepted); err != nil {
			return err
		}
		return txRepo.CreateContact(&models.Contact{
			UserID:    acceptorID,
			ContactID: requestorID,
			Status:    models.ContactStatusAccepted,
		})
	}); err != nil {
		return err
	}
	s.publishEvent("user/contact/accepted", map[string]interface{}{
		"user_id":    acceptorID,
		"contact_id": requestorID,
	})
	return nil
}

// AcceptContactRequest accepts a contact request
func (s *contactService) AcceptContactRequest(userID, requestorID uuid.UUID) error {
	request, err := s.repo.GetContact(requestorID, userID)
	if err != nil {
		return errors.New("contact request not found")
	}
	if request.Status != models.ContactStatusPending {
		return errors.New("request is not pending")
	}
	return s.acceptBothWays(userID, requestorID)
}

// RejectContactRequest rejects a contact request
func (s *contactService) RejectContactRequest(userID, requestorID uuid.UUID) error {
	// Delete the request
	return s.repo.DeleteContact(requestorID, userID)
}

// RemoveContact removes a contact
func (s *contactService) RemoveContact(userID, contactID uuid.UUID) error {
	// Remove both directions; treat "not found" as success since the goal is removal.
	if err := s.repo.DeleteContact(userID, contactID); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err := s.repo.DeleteContact(contactID, userID); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	// Publish MQTT event
	s.publishEvent("user/contact/removed", map[string]interface{}{
		"user_id":    userID,
		"contact_id": contactID,
	})

	return nil
}

// BlockUser blocks a user
func (s *contactService) BlockUser(userID, contactID uuid.UUID) error {
	// Remove existing contact in both directions before writing the block row.
	// Treat record-not-found as a no-op; log anything else as a warning.
	if err := s.repo.DeleteContact(userID, contactID); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		s.logger.WithError(err).WithFields(logrus.Fields{
			"user_id": userID, "contact_id": contactID,
		}).Warn("Failed to delete contact row during block operation")
	}
	if err := s.repo.DeleteContact(contactID, userID); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		s.logger.WithError(err).WithFields(logrus.Fields{
			"user_id": contactID, "contact_id": userID,
		}).Warn("Failed to delete reverse contact row during block operation")
	}

	// Create blocked contact
	contact := &models.Contact{
		UserID:    userID,
		ContactID: contactID,
		Status:    models.ContactStatusBlocked,
	}

	if err := s.repo.CreateContact(contact); err != nil {
		return err
	}

	// Publish to Redis cache (24-hour TTL)
	if s.redisClient != nil {
		redisKey := fmt.Sprintf("block:%s:%s", userID, contactID)
		s.redisClient.Set(s.ctx, redisKey, "1", 24*time.Hour)
	}

	// Publish MQTT event
	s.publishEvent("user/contact/blocked", map[string]interface{}{
		"blocker_id": userID,
		"blocked_id": contactID,
	})

	return nil
}

// UnblockUser unblocks a user
func (s *contactService) UnblockUser(userID, contactID uuid.UUID) error {
	if err := s.repo.DeleteContact(userID, contactID); err != nil {
		return err
	}

	// Remove from Redis cache
	if s.redisClient != nil {
		redisKey := fmt.Sprintf("block:%s:%s", userID, contactID)
		s.redisClient.Del(s.ctx, redisKey)
	}

	// Publish MQTT event
	s.publishEvent("user/contact/unblocked", map[string]interface{}{
		"blocker_id": userID,
		"blocked_id": contactID,
	})

	return nil
}

// GetContacts gets all accepted contacts
func (s *contactService) GetContacts(userID uuid.UUID) ([]models.Contact, error) {
	return s.repo.GetContacts(userID, models.ContactStatusAccepted)
}

// GetBlockedUsers gets all blocked users
func (s *contactService) GetBlockedUsers(userID uuid.UUID) ([]models.Contact, error) {
	return s.repo.GetContacts(userID, models.ContactStatusBlocked)
}

// GetPendingRequests gets all pending contact requests
func (s *contactService) GetPendingRequests(userID uuid.UUID) ([]models.Contact, error) {
	return s.repo.GetPendingRequests(userID)
}

// GetSentRequests gets all sent contact requests
func (s *contactService) GetSentRequests(userID uuid.UUID) ([]models.Contact, error) {
	return s.repo.GetSentRequests(userID)
}

// IsContact checks if two users are contacts
func (s *contactService) IsContact(userID, contactID uuid.UUID) (bool, error) {
	return s.repo.IsContact(userID, contactID)
}

// IsBlocked checks if a user has blocked another user
func (s *contactService) IsBlocked(userID, contactID uuid.UUID) (bool, error) {
	return s.repo.IsBlocked(userID, contactID)
}

func (s *contactService) publishEvent(topic string, payload interface{}) {
	if s.mqttClient != nil {
		if err := s.mqttClient.PublishEvent(topic, payload); err != nil {
			s.logger.WithError(err).WithField("topic", topic).Warn("Failed to publish MQTT event")
		}
	}
}

// SettingsService handles user settings business logic
type SettingsService interface {
	GetSettings(userID uuid.UUID) (*models.UserSettings, error)
	UpdateSettings(userID uuid.UUID, updates map[string]interface{}) (*models.UserSettings, error)
	GetPrivacySettings(userID uuid.UUID) (*models.PrivacySettings, error)
	UpdatePrivacySettings(userID uuid.UUID, updates map[string]interface{}) (*models.PrivacySettings, error)
}

type settingsService struct {
	repo repository.SettingsRepository
}

// NewSettingsService creates a new settings service
func NewSettingsService(repo repository.SettingsRepository) SettingsService {
	return &settingsService{repo: repo}
}

// GetSettings gets user settings
func (s *settingsService) GetSettings(userID uuid.UUID) (*models.UserSettings, error) {
	return s.repo.GetSettings(userID)
}

// UpdateSettings updates user settings
func (s *settingsService) UpdateSettings(userID uuid.UUID, updates map[string]interface{}) (*models.UserSettings, error) {
	if err := s.repo.UpdateSettings(userID, updates); err != nil {
		return nil, err
	}
	return s.repo.GetSettings(userID)
}

// GetPrivacySettings gets user privacy settings
func (s *settingsService) GetPrivacySettings(userID uuid.UUID) (*models.PrivacySettings, error) {
	return s.repo.GetPrivacySettings(userID)
}

// UpdatePrivacySettings updates user privacy settings
func (s *settingsService) UpdatePrivacySettings(userID uuid.UUID, updates map[string]interface{}) (*models.PrivacySettings, error) {
	if err := s.repo.UpdatePrivacySettings(userID, updates); err != nil {
		return nil, err
	}
	return s.repo.GetPrivacySettings(userID)
}
