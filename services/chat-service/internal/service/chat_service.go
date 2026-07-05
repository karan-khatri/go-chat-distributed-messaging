package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/chat-service/internal/models"
	"github.com/karan-khatri/chat-app/chat-service/internal/repository"
	"github.com/karan-khatri/chat-app/chat-service/pkg/cache"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// blockCheckTransport is a shared HTTP transport for internal block-check calls.
var blockCheckTransport = &http.Transport{
	MaxIdleConnsPerHost: 10,
	IdleConnTimeout:     30 * time.Second,
	DialContext: (&net.Dialer{
		Timeout: 3 * time.Second,
	}).DialContext,
}

var blockCheckHTTPClient = &http.Client{
	Transport: blockCheckTransport,
	Timeout:   3 * time.Second,
}

type MQTTClient interface {
	PublishEvent(topic string, payload interface{}) error
}

type ChatService interface {
	// Conversations
	CreateDirectConversation(user1ID, user2ID uuid.UUID) (*models.Conversation, error)
	CreateGroupConversation(creatorID uuid.UUID, name string, participantIDs []uuid.UUID) (*models.Conversation, error)
	GetConversation(conversationID, userID uuid.UUID) (*models.Conversation, error)
	GetUserConversations(userID uuid.UUID) ([]models.Conversation, error)
	GetParticipants(conversationID uuid.UUID) ([]models.Participant, error)

	// Messages
	SendMessage(conversationID, senderID uuid.UUID, content string, messageType models.MessageType, replyToID *uuid.UUID) (*models.Message, error)
	EditMessage(messageID, userID uuid.UUID, content string) (*models.Message, error)
	GetMessages(conversationID, userID uuid.UUID, limit, offset int) ([]models.Message, error)
	MarkAsRead(conversationID, userID uuid.UUID) error
	DeleteMessage(messageID, userID uuid.UUID) (conversationID uuid.UUID, err error)

	// Participants
	UpdateParticipantRole(conversationID, callerID, targetID uuid.UUID, role string) error

	// Blocking
	IsBlocked(user1ID, user2ID uuid.UUID) (bool, error)
}

type chatService struct {
	repo           repository.ChatRepository
	mqttClient     MQTTClient
	blockingCache  *cache.BlockingCache
	userServiceURL string // base URL for internal block-check fallback
	internalSecret string // sent as X-Internal-Secret on calls to user-service
	db             *gorm.DB
	logger         *logrus.Logger
}

// NewChatService creates a new chat service.
func NewChatService(repo repository.ChatRepository, mqttClient MQTTClient, blockingCache *cache.BlockingCache, userServiceURL, internalSecret string, db *gorm.DB, logger *logrus.Logger) ChatService {
	return &chatService{
		repo:           repo,
		mqttClient:     mqttClient,
		blockingCache:  blockingCache,
		userServiceURL: userServiceURL,
		internalSecret: internalSecret,
		db:             db,
		logger:         logger,
	}
}

func (s *chatService) CreateDirectConversation(user1ID, user2ID uuid.UUID) (*models.Conversation, error) {
	existing, err := s.repo.GetDirectConversation(user1ID, user2ID)
	if err == nil && existing.ID != uuid.Nil {
		return existing, nil
	}

	conversation := &models.Conversation{
		Type:      models.ConversationTypeDirect,
		CreatedBy: user1ID,
	}
	participants := []models.Participant{
		{UserID: user1ID, Role: "member"},
		{UserID: user2ID, Role: "member"},
	}

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.CreateConversation(conversation); err != nil {
			return err
		}
		for i := range participants {
			participants[i].ConversationID = conversation.ID
			if err := txRepo.AddParticipant(&participants[i]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	conversation.Participants = participants
	s.publishEvent("chat/conversation/created", map[string]interface{}{
		"conversation_id": conversation.ID,
		"type":            conversation.Type,
		"participants":    []uuid.UUID{user1ID, user2ID},
	})
	return conversation, nil
}

// addMemberParticipants adds all participantIDs as members, skipping creatorID.
func addMemberParticipants(txRepo repository.ChatRepository, conversationID, creatorID uuid.UUID, participantIDs []uuid.UUID) error {
	for _, userID := range participantIDs {
		if userID == creatorID {
			continue
		}
		p := models.Participant{ConversationID: conversationID, UserID: userID, Role: "member"}
		if err := txRepo.AddParticipant(&p); err != nil {
			return err
		}
	}
	return nil
}

const maxGroupSize = 256

func (s *chatService) CreateGroupConversation(creatorID uuid.UUID, name string, participantIDs []uuid.UUID) (*models.Conversation, error) {
	if len(participantIDs) < 2 {
		return nil, errors.New("group conversation requires at least 2 participants")
	}

	if len(participantIDs) > maxGroupSize {
		return nil, ErrGroupTooLarge
	}

	conversation := &models.Conversation{
		Type:      models.ConversationTypeGroup,
		Name:      &name,
		CreatedBy: creatorID,
	}

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.CreateConversation(conversation); err != nil {
			return err
		}
		creator := models.Participant{ConversationID: conversation.ID, UserID: creatorID, Role: "admin"}
		if err := txRepo.AddParticipant(&creator); err != nil {
			return err
		}
		return addMemberParticipants(txRepo, conversation.ID, creatorID, participantIDs)
	}); err != nil {
		if strings.Contains(err.Error(), "violates foreign key constraint") {
			return nil, ErrInvalidParticipants
		}
		return nil, err
	}

	s.publishEvent("chat/conversation/created", map[string]interface{}{
		"conversation_id": conversation.ID,
		"type":            conversation.Type,
		"name":            name,
		"created_by":      creatorID,
		"participants":    participantIDs,
	})
	return conversation, nil
}

func (s *chatService) GetConversation(conversationID, userID uuid.UUID) (*models.Conversation, error) {
	participant, err := s.repo.GetParticipant(conversationID, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("you are not a participant in this conversation")
		}
		return nil, err
	}

	if !participant.IsActive {
		return nil, errors.New("you have left this conversation")
	}

	return s.repo.GetConversationByID(conversationID)
}

func (s *chatService) GetUserConversations(userID uuid.UUID) ([]models.Conversation, error) {
	return s.repo.GetUserConversations(userID)
}

func (s *chatService) GetParticipants(conversationID uuid.UUID) ([]models.Participant, error) {
	return s.repo.GetParticipants(conversationID)
}

func (s *chatService) SendMessage(conversationID, senderID uuid.UUID, content string, messageType models.MessageType, replyToID *uuid.UUID) (*models.Message, error) {
	participant, err := s.repo.GetParticipant(conversationID, senderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("you are not a participant in this conversation")
		}
		return nil, err
	}

	if !participant.IsActive {
		return nil, errors.New("you have left this conversation")
	}

	participants, err := s.repo.GetParticipants(conversationID)
	if err != nil {
		return nil, err
	}

	for _, p := range participants {
		if p.UserID == senderID || !p.IsActive {
			continue
		}

		blocked, err := s.IsBlocked(p.UserID, senderID)
		if err == nil && blocked {
			return nil, errors.New("message cannot be sent - you are blocked by this user")
		}

		blocked, err = s.IsBlocked(senderID, p.UserID)
		if err == nil && blocked {
			return nil, errors.New("message cannot be sent - you have blocked this user")
		}
	}

	message := &models.Message{
		ConversationID: conversationID,
		SenderID:       senderID,
		Content:        content,
		MessageType:    messageType,
		Status:         models.MessageStatusSent,
		ReplyToID:      replyToID,
	}

	if err := s.repo.CreateMessage(message); err != nil {
		return nil, err
	}

	if err := s.repo.UpdateConversationLastMessage(conversationID, content, message.CreatedAt); err != nil {
		s.logger.WithError(err).Warn("failed to update conversation last message")
	}

	// SQL expression avoids stale-read write-back races under concurrent sends.
	for _, p := range participants {
		if p.UserID != senderID {
			if err := s.repo.IncrementUnreadCount(conversationID, p.UserID); err != nil {
				s.logger.WithError(err).WithField("user_id", p.UserID).Warn("failed to increment unread count")
			}
		}
	}

	s.publishEvent("chat/message/sent", map[string]interface{}{
		"message_id":      message.ID,
		"conversation_id": conversationID,
		"sender_id":       senderID,
		"content":         content,
		"message_type":    messageType,
		"created_at":      message.CreatedAt,
		"participants":    s.getParticipantIDs(participants),
	})

	return message, nil
}

func (s *chatService) GetMessages(conversationID, userID uuid.UUID, limit, offset int) ([]models.Message, error) {
	_, err := s.repo.GetParticipant(conversationID, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("you are not a participant in this conversation")
		}
		return nil, err
	}

	if limit <= 0 || limit > 100 {
		limit = 50
	}

	return s.repo.GetMessages(conversationID, limit, offset)
}

func (s *chatService) MarkAsRead(conversationID, userID uuid.UUID) error {
	return s.repo.UpdateLastRead(conversationID, userID, time.Now())
}

// EditMessage updates a message's content. Only the original sender may edit.
func (s *chatService) EditMessage(messageID, userID uuid.UUID, content string) (*models.Message, error) {
	msg, err := s.repo.GetMessageByID(messageID)
	if err != nil {
		return nil, ErrMessageNotFound
	}
	if msg.SenderID != userID {
		return nil, ErrNotMessageSender
	}
	if msg.IsDeleted {
		return nil, ErrMessageDeleted
	}
	if err := s.repo.UpdateMessage(messageID, content); err != nil {
		return nil, err
	}
	msg.Content = content
	msg.IsEdited = true
	return msg, nil
}

// UpdateParticipantRole changes a participant's role. Caller must be an admin.
func (s *chatService) UpdateParticipantRole(conversationID, callerID, targetID uuid.UUID, role string) error {
	if role != "admin" && role != "member" {
		return errors.New("role must be 'admin' or 'member'")
	}
	caller, err := s.repo.GetParticipant(conversationID, callerID)
	if err != nil {
		return ErrNotParticipant
	}
	if caller.Role != "admin" {
		return errors.New("only admins can change participant roles")
	}
	_, err = s.repo.GetParticipant(conversationID, targetID)
	if err != nil {
		return ErrTargetNotParticipant
	}
	return s.repo.UpdateParticipantRole(conversationID, targetID, role)
}

// DeleteMessage soft-deletes a message and returns the conversation ID for WS fan-out.
func (s *chatService) DeleteMessage(messageID, userID uuid.UUID) (uuid.UUID, error) {
	message, err := s.repo.GetMessageByID(messageID)
	if err != nil {
		return uuid.Nil, err
	}
	if message.SenderID != userID {
		return uuid.Nil, ErrNotMessageOwner
	}
	if err := s.repo.DeleteMessage(messageID); err != nil {
		return uuid.Nil, err
	}
	return message.ConversationID, nil
}

// IsBlocked checks if blockerID has blocked blockedID.
// Layer 1: in-memory cache. Layer 2: Redis. Layer 3: HTTP call to user-service DB.
func (s *chatService) IsBlocked(blockerID, blockedID uuid.UUID) (bool, error) {
	if s.blockingCache != nil {
		isBlocked, foundInCache, err := s.blockingCache.IsBlocked(blockerID, blockedID)
		if err == nil && foundInCache {
			return isBlocked, nil
		}
	}

		blocked, err := s.checkBlockViaUserService(blockerID, blockedID)
	if err != nil {
		// Fail-open only when user-service is completely unreachable; log the failure
		return false, fmt.Errorf("block check failed: %w", err)
	}

	if s.blockingCache != nil && blocked {
		_ = s.blockingCache.SetBlocked(blockerID, blockedID)
	}

	return blocked, nil
}

func (s *chatService) checkBlockViaUserService(blockerID, blockedID uuid.UUID) (bool, error) {
	if s.userServiceURL == "" {
		return false, nil
	}

	url := fmt.Sprintf("%s/internal/blocks/check?blocker=%s&blocked=%s",
		s.userServiceURL, blockerID, blockedID)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return false, fmt.Errorf("failed to build block-check request: %w", err)
	}
	if s.internalSecret != "" {
		req.Header.Set("X-Internal-Secret", s.internalSecret)
	}
	resp, err := blockCheckHTTPClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("user-service unreachable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("user-service returned %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, err
	}

	var result struct {
		Blocked bool `json:"blocked"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return false, err
	}

	return result.Blocked, nil
}

func (s *chatService) publishEvent(topic string, payload interface{}) {
	if s.mqttClient != nil {
		if err := s.mqttClient.PublishEvent(topic, payload); err != nil {
			s.logger.WithError(err).WithField("topic", topic).Warn("failed to publish MQTT event")
		}
	}
}

func (s *chatService) getParticipantIDs(participants []models.Participant) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(participants))
	for _, p := range participants {
		ids = append(ids, p.UserID)
	}
	return ids
}

