package handler

import (
	"encoding/json"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/notification-service/internal/service"
	"github.com/sirupsen/logrus"
)

// MQTTHandler subscribes to system events and dispatches notifications.
type MQTTHandler struct {
	svc    service.NotificationService
	logger *logrus.Logger
}

func NewMQTTHandler(svc service.NotificationService, logger *logrus.Logger) *MQTTHandler {
	return &MQTTHandler{svc: svc, logger: logger}
}

// mqttEnvelope is the standard event wrapper produced by all services' PublishEvent.
type mqttEnvelope struct {
	Payload json.RawMessage `json:"payload"`
}

// HandleMessageSent subscribes to chat/message/sent and notifies all recipients.
func (h *MQTTHandler) HandleMessageSent() mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		var envelope mqttEnvelope
		if err := json.Unmarshal(msg.Payload(), &envelope); err != nil {
			h.logger.WithError(err).Error("Failed to unmarshal message sent envelope")
			return
		}

		var payload struct {
			MessageID      uuid.UUID   `json:"message_id"`
			ConversationID uuid.UUID   `json:"conversation_id"`
			SenderID       uuid.UUID   `json:"sender_id"`
			Content        string      `json:"content"`
			Participants   []uuid.UUID `json:"participants"`
		}
		if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
			h.logger.WithError(err).Error("Failed to unmarshal message sent payload")
			return
		}

		preview := payload.Content
		if len(preview) > 100 {
			preview = preview[:100] + "…"
		}

		for _, recipientID := range payload.Participants {
			if recipientID == payload.SenderID {
				continue
			}
			if err := h.svc.SendMessageNotification(recipientID, payload.SenderID, payload.ConversationID, preview); err != nil {
				h.logger.WithError(err).WithField("recipient_id", recipientID).Warn("Failed to send message notification")
			}
		}
	}
}

// HandleContactRequested subscribes to user/contact/requested and notifies the target.
func (h *MQTTHandler) HandleContactRequested() mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		var envelope mqttEnvelope
		if err := json.Unmarshal(msg.Payload(), &envelope); err != nil {
			h.logger.WithError(err).Error("Failed to unmarshal contact requested envelope")
			return
		}

		var payload struct {
			UserID    uuid.UUID `json:"user_id"`
			ContactID uuid.UUID `json:"contact_id"`
		}
		if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
			h.logger.WithError(err).Error("Failed to unmarshal contact requested payload")
			return
		}

		if err := h.svc.SendContactRequestNotification(payload.ContactID, payload.UserID); err != nil {
			h.logger.WithError(err).Warn("Failed to send contact request notification")
		}
	}
}

// HandleContactAccepted subscribes to user/contact/accepted and notifies the original requester.
func (h *MQTTHandler) HandleContactAccepted() mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		var envelope mqttEnvelope
		if err := json.Unmarshal(msg.Payload(), &envelope); err != nil {
			h.logger.WithError(err).Error("Failed to unmarshal contact accepted envelope")
			return
		}

		var payload struct {
			UserID    uuid.UUID `json:"user_id"`
			ContactID uuid.UUID `json:"contact_id"`
		}
		if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
			h.logger.WithError(err).Error("Failed to unmarshal contact accepted payload")
			return
		}

		if err := h.svc.SendContactAcceptedNotification(payload.ContactID, payload.UserID); err != nil {
			h.logger.WithError(err).Warn("Failed to send contact accepted notification")
		}
	}
}
