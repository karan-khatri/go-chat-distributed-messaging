package handler

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/models"
	"github.com/karan-khatri/chat-app/user-service/internal/repository"
	"github.com/sirupsen/logrus"
)

// MQTTHandler handles MQTT events
type MQTTHandler struct {
	userRepo     repository.UserRepository
	settingsRepo repository.SettingsRepository
	logger       *logrus.Logger
}

// NewMQTTHandler creates a new MQTT handler
func NewMQTTHandler(userRepo repository.UserRepository, settingsRepo repository.SettingsRepository, logger *logrus.Logger) *MQTTHandler {
	return &MQTTHandler{
		userRepo:     userRepo,
		settingsRepo: settingsRepo,
		logger:       logger,
	}
}

// mqttEnvelope is the standard event wrapper produced by all services' PublishEvent.
type mqttEnvelope struct {
	Payload json.RawMessage `json:"payload"`
}

// HandleUserRegistered handles user registration events from auth service
func (h *MQTTHandler) HandleUserRegistered() mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		if err := h.processUserRegistered(msg.Payload()); err != nil {
			h.logger.WithError(err).Error("Failed to process user registered event")
		}
	}
}

func (h *MQTTHandler) processUserRegistered(raw []byte) error {
	userID, email, firstName, lastName, err := h.parseRegisteredPayload(raw)
	if err != nil {
		return err
	}

	if exists := h.profileExists(userID); exists {
		return nil
	}

	username := usernameFromEmail(email)

	profile := &models.UserProfile{
		UserID:    userID,
		Username:  username,
		FirstName: firstName,
		LastName:  lastName,
	}
	if err := createProfileWithRetry(h.userRepo, profile, 5); err != nil {
		return err
	}

	h.createDefaultSettings(userID)
	h.createDefaultPrivacySettings(userID)

	h.logger.WithFields(logrus.Fields{
		"user_id":  userID,
		"email":    email,
		"username": username,
	}).Info("Auto-created profile and settings for new user")

	return nil
}

func (h *MQTTHandler) parseRegisteredPayload(raw []byte) (userID uuid.UUID, email, firstName, lastName string, err error) {
	var envelope mqttEnvelope
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return
	}

	var payload struct {
		UserID   string `json:"user_id"`
		Email    string `json:"email"`
		FullName string `json:"full_name"`
	}
	if err = json.Unmarshal(envelope.Payload, &payload); err != nil {
		return
	}

	userID, err = uuid.Parse(payload.UserID)
	if err != nil {
		return
	}

	firstName = payload.FullName
	if parts := strings.SplitN(payload.FullName, " ", 2); len(parts) == 2 {
		firstName = parts[0]
		lastName = parts[1]
	}
	email = payload.Email
	return
}

func (h *MQTTHandler) profileExists(userID uuid.UUID) bool {
	_, err := h.userRepo.GetProfileByID(userID)
	if err == nil {
		h.logger.WithField("user_id", userID).Warn("Profile already exists, skipping auto-creation")
		return true
	}
	return false
}

// randomHex returns a hex string of exactly n characters (reads ceil(n/2) random bytes).
func randomHex(n int) string {
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)[:n]
}

// isUniqueViolation reports whether err is a Postgres unique-constraint violation.
// It checks via string matching since github.com/lib/pq is not a direct dependency.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

// createProfileWithRetry attempts to create a profile, appending a random hex
// suffix to the username on each unique-constraint collision, up to maxRetries times.
func createProfileWithRetry(repo repository.UserRepository, profile *models.UserProfile, maxRetries int) error {
	base := profile.Username
	for i := 0; i < maxRetries; i++ {
		if i > 0 {
			suffix := randomHex(4)
			profile.Username = fmt.Sprintf("%s_%s", base, suffix)
		}
		err := repo.CreateProfile(profile)
		if err == nil {
			return nil
		}
		if !isUniqueViolation(err) {
			return err
		}
	}
	return fmt.Errorf("could not generate unique username after %d attempts", maxRetries)
}

func usernameFromEmail(email string) string {
	localPart := strings.SplitN(email, "@", 2)[0]
	var b strings.Builder
	for _, r := range localPart {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	username := b.String()
	if username == "" {
		username = "user"
	}
	if len(username) > 30 {
		username = username[:30]
	}
	return username
}

func (h *MQTTHandler) createDefaultSettings(userID uuid.UUID) {
	settings := &models.UserSettings{
		UserID:                userID,
		NotificationsEnabled:  true,
		EmailNotifications:    true,
		PushNotifications:     true,
		MessageSoundEnabled:   true,
		ShowReadReceipts:      true,
		ShowTypingIndicator:   true,
		ShowOnlineStatus:      true,
		ShowLastSeen:          true,
		Theme:                 "light",
		Language:              "en",
		Timezone:              "UTC",
		MessagePreviewEnabled: true,
		GroupInvitesEnabled:   true,
	}
	if err := h.settingsRepo.CreateSettings(settings); err != nil {
		h.logger.WithError(err).WithField("user_id", userID).Warn("Failed to create default settings")
	}
}

func (h *MQTTHandler) createDefaultPrivacySettings(userID uuid.UUID) {
	ps := &models.PrivacySettings{
		UserID:                 userID,
		ProfileVisibility:      "everyone",
		LastSeenVisibility:     "everyone",
		OnlineStatusVisibility: "everyone",
		WhoCanMessageMe:        "everyone",
		WhoCanAddToGroups:      "everyone",
		ReadReceiptsEnabled:    true,
		BlockedUsersOnly:       false,
	}
	if err := h.settingsRepo.CreatePrivacySettings(ps); err != nil {
		h.logger.WithError(err).WithField("user_id", userID).Warn("Failed to create default privacy settings")
	}
}

// HandleUserDeleted handles user deletion events from auth service
func (h *MQTTHandler) HandleUserDeleted() mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		if err := h.processUserDeleted(msg.Payload()); err != nil {
			h.logger.WithError(err).Error("Failed to process user deleted event")
		}
	}
}

func (h *MQTTHandler) processUserDeleted(raw []byte) error {
	var envelope mqttEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}

	var payload struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return err
	}

	userID, err := uuid.Parse(payload.UserID)
	if err != nil {
		return err
	}

	if err := h.userRepo.DeleteProfile(userID); err != nil {
		return err
	}

	h.logger.WithField("user_id", userID).Info("Deleted profile for user")
	return nil
}
