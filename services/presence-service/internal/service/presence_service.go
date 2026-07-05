package service

import (
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/presence-service/internal/models"
	"github.com/karan-khatri/chat-app/presence-service/internal/repository"
	"github.com/sirupsen/logrus"
)

// MQTTPublisher interface for publishing events
type MQTTPublisher interface {
	PublishEvent(topic string, payload interface{}) error
}

// PresenceService handles business logic for user presence
type PresenceService interface {
	SetPresence(userID uuid.UUID, status models.PresenceStatus, customMessage string) error
	GetPresence(userID uuid.UUID) (*models.UserPresence, error)
	GetPresenceMultiple(userIDs []uuid.UUID) ([]models.UserPresence, error)
	GetOnlineUsers() ([]uuid.UUID, error)
	IsOnline(userID uuid.UUID) (bool, error)
	GetLastSeen(userID uuid.UUID) (time.Time, error)

	// Heartbeat to keep presence alive
	Heartbeat(userID uuid.UUID) error
}

type presenceService struct {
	repo       repository.PresenceRepository
	mqttClient MQTTPublisher
	logger     *logrus.Logger
}

// NewPresenceService creates a new presence service
func NewPresenceService(repo repository.PresenceRepository, mqttClient MQTTPublisher, logger *logrus.Logger) PresenceService {
	return &presenceService{
		repo:       repo,
		mqttClient: mqttClient,
		logger:     logger,
	}
}

// SetPresence sets a user's presence status
func (s *presenceService) SetPresence(userID uuid.UUID, status models.PresenceStatus, customMessage string) error {
	if err := s.repo.SetPresence(userID, status, customMessage); err != nil {
		return err
	}

	// Publish MQTT event
	s.publishEvent("user/presence/updated", models.PresenceEvent{
		UserID:        userID,
		Status:        status,
		Timestamp:     time.Now(),
		CustomMessage: customMessage,
	})

	return nil
}

// GetPresence gets a user's presence status
func (s *presenceService) GetPresence(userID uuid.UUID) (*models.UserPresence, error) {
	return s.repo.GetPresence(userID)
}

// GetPresenceMultiple gets presence for multiple users
func (s *presenceService) GetPresenceMultiple(userIDs []uuid.UUID) ([]models.UserPresence, error) {
	return s.repo.GetPresenceMultiple(userIDs)
}

// GetOnlineUsers gets all online users
func (s *presenceService) GetOnlineUsers() ([]uuid.UUID, error) {
	return s.repo.GetOnlineUsers()
}

// IsOnline checks if a user is online
func (s *presenceService) IsOnline(userID uuid.UUID) (bool, error) {
	return s.repo.IsOnline(userID)
}

// GetLastSeen gets when a user was last seen
func (s *presenceService) GetLastSeen(userID uuid.UUID) (time.Time, error) {
	return s.repo.GetLastSeen(userID)
}

// Heartbeat keeps the user's presence alive by refreshing the Redis TTL.
// It avoids a full read-modify-write cycle: the existing presence document is
// left untouched; only the key TTL and the online-users sorted-set score are
// updated.
func (s *presenceService) Heartbeat(userID uuid.UUID) error {
	return s.repo.RefreshPresenceTTL(userID)
}

// Helper functions

func (s *presenceService) publishEvent(topic string, payload interface{}) {
	if s.mqttClient == nil {
		return
	}
	if err := s.mqttClient.PublishEvent(topic, payload); err != nil {
		s.logger.WithError(err).WithField("topic", topic).Warn("Failed to publish MQTT event")
	}
}
