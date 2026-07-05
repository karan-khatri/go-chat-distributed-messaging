package handler

import (
	"encoding/json"

	"github.com/karan-khatri/chat-app/presence-service/internal/service"
	"github.com/sirupsen/logrus"
)

// MQTTHandler handles MQTT events for presence service
type MQTTHandler struct {
	service service.PresenceService
	logger  *logrus.Logger
}

// NewMQTTHandler creates a new MQTT handler
func NewMQTTHandler(service service.PresenceService, logger *logrus.Logger) *MQTTHandler {
	return &MQTTHandler{
		service: service,
		logger:  logger,
	}
}

// HandleUserDeleted handles when a user is deleted (set offline)
func (h *MQTTHandler) HandleUserDeleted() func(topic string, payload []byte) {
	return func(topic string, payload []byte) {
		var envelope struct {
			Payload struct {
				UserID string `json:"user_id"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			h.logger.WithError(err).Warn("Failed to parse user_deleted event")
			return
		}

		h.logger.WithFields(logrus.Fields{
			"user_id": envelope.Payload.UserID,
		}).Info("User deleted event received — WebSocket disconnect will clear presence")
	}
}
