package service

import (
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/notification-service/internal/models"
	"github.com/karan-khatri/chat-app/notification-service/internal/repository"
	"github.com/sirupsen/logrus"
)

// NotificationService dispatches and persists notifications.
type NotificationService interface {
	SendMessageNotification(recipientID uuid.UUID, senderID uuid.UUID, conversationID uuid.UUID, preview string) error
	SendContactRequestNotification(targetID uuid.UUID, requesterID uuid.UUID) error
	SendContactAcceptedNotification(requesterID uuid.UUID, acceptorID uuid.UUID) error
}

type notificationService struct {
	repo   repository.NotificationRepository
	logger *logrus.Logger
}

func NewNotificationService(repo repository.NotificationRepository, logger *logrus.Logger) NotificationService {
	return &notificationService{repo: repo, logger: logger}
}

func (s *notificationService) SendMessageNotification(recipientID, senderID, conversationID uuid.UUID, preview string) error {
	n := &models.Notification{
		UserID: recipientID,
		Type:   models.TypeNewMessage,
		Title:  "New message",
		Body:   preview,
		Data: map[string]string{
			"sender_id":       senderID.String(),
			"conversation_id": conversationID.String(),
		},
	}
	if err := s.repo.Save(n); err != nil {
		s.logger.WithError(err).WithField("recipient_id", recipientID).Warn("Failed to persist message notification")
		return err
	}
	s.logger.WithFields(logrus.Fields{
		"recipient_id":    recipientID,
		"conversation_id": conversationID,
	}).Info("Message notification stored")
	return nil
}

func (s *notificationService) SendContactRequestNotification(targetID, requesterID uuid.UUID) error {
	n := &models.Notification{
		UserID: targetID,
		Type:   models.TypeContactRequest,
		Title:  "New contact request",
		Body:   "Someone wants to connect with you",
		Data:   map[string]string{"requester_id": requesterID.String()},
	}
	if err := s.repo.Save(n); err != nil {
		s.logger.WithError(err).Warn("Failed to persist contact request notification")
		return err
	}
	return nil
}

func (s *notificationService) SendContactAcceptedNotification(requesterID, acceptorID uuid.UUID) error {
	n := &models.Notification{
		UserID: requesterID,
		Type:   models.TypeContactAccepted,
		Title:  "Contact request accepted",
		Body:   "Your contact request was accepted",
		Data:   map[string]string{"acceptor_id": acceptorID.String()},
	}
	if err := s.repo.Save(n); err != nil {
		s.logger.WithError(err).Warn("Failed to persist contact accepted notification")
		return err
	}
	return nil
}
