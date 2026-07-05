package repository

import (
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/chat-service/internal/models"
	"gorm.io/gorm"
)

type ChatRepository interface {
	CreateConversation(conversation *models.Conversation) error
	GetConversationByID(conversationID uuid.UUID) (*models.Conversation, error)
	GetUserConversations(userID uuid.UUID) ([]models.Conversation, error)
	GetDirectConversation(user1ID, user2ID uuid.UUID) (*models.Conversation, error)
	UpdateConversationLastMessage(conversationID uuid.UUID, message string, timestamp time.Time) error

	AddParticipant(participant *models.Participant) error
	GetParticipants(conversationID uuid.UUID) ([]models.Participant, error)
	GetParticipant(conversationID, userID uuid.UUID) (*models.Participant, error)
	UpdateLastRead(conversationID, userID uuid.UUID, timestamp time.Time) error
	UpdateUnreadCount(conversationID, userID uuid.UUID, count int) error
	// IncrementUnreadCount atomically increments the unread counter for a participant.
	// Using a single SQL expression avoids lost-update races under concurrent writes.
	IncrementUnreadCount(conversationID, userID uuid.UUID) error
	RemoveParticipant(conversationID, userID uuid.UUID) error

	CreateMessage(message *models.Message) error
	GetMessageByID(messageID uuid.UUID) (*models.Message, error)
	GetMessages(conversationID uuid.UUID, limit, offset int) ([]models.Message, error)
	UpdateMessageStatus(messageID uuid.UUID, status models.MessageStatus) error
	UpdateMessage(messageID uuid.UUID, content string) error
	DeleteMessage(messageID uuid.UUID) error

	UpdateParticipantRole(conversationID, userID uuid.UUID, role string) error

	// WithTx returns a repository scoped to the given transaction.
	WithTx(tx *gorm.DB) ChatRepository
}

const (
	whereID              = "id = ?"
	whereConvUser        = "conversation_id = ? AND user_id = ?"
)

type chatRepository struct {
	db *gorm.DB
}

func NewChatRepository(db *gorm.DB) ChatRepository {
	return &chatRepository{db: db}
}

func (r *chatRepository) WithTx(tx *gorm.DB) ChatRepository {
	return &chatRepository{db: tx}
}

func (r *chatRepository) CreateConversation(conversation *models.Conversation) error {
	return r.db.Create(conversation).Error
}

func (r *chatRepository) GetConversationByID(conversationID uuid.UUID) (*models.Conversation, error) {
	var conversation models.Conversation
	err := r.db.Preload("Participants").First(&conversation, whereID, conversationID).Error
	if err != nil {
		return nil, err
	}
	return &conversation, nil
}

func (r *chatRepository) GetUserConversations(userID uuid.UUID) ([]models.Conversation, error) {
	var conversations []models.Conversation
	err := r.db.
		Joins("JOIN participants ON participants.conversation_id = conversations.id").
		Where("participants.user_id = ? AND participants.is_active = ?", userID, true).
		Order("conversations.last_message_at DESC NULLS LAST, conversations.created_at DESC").
		Preload("Participants").
		Find(&conversations).Error

	return conversations, err
}

func (r *chatRepository) GetDirectConversation(user1ID, user2ID uuid.UUID) (*models.Conversation, error) {
	var conversation models.Conversation

	err := r.db.Raw(`
		SELECT c.* FROM conversations c
		WHERE c.type = 'direct'
		AND c.id IN (
			SELECT conversation_id FROM participants
			WHERE user_id IN (?, ?)
			GROUP BY conversation_id
			HAVING COUNT(DISTINCT user_id) = 2
		)
		LIMIT 1
	`, user1ID, user2ID).Scan(&conversation).Error

	if err != nil {
		return nil, err
	}

	if conversation.ID != uuid.Nil {
		r.db.Where("conversation_id = ?", conversation.ID).Find(&conversation.Participants)
	}

	return &conversation, nil
}

func (r *chatRepository) UpdateConversationLastMessage(conversationID uuid.UUID, message string, timestamp time.Time) error {
	return r.db.Model(&models.Conversation{}).
		Where(whereID, conversationID).
		Updates(map[string]interface{}{
			"last_message":    message,
			"last_message_at": timestamp,
		}).Error
}

func (r *chatRepository) AddParticipant(participant *models.Participant) error {
	return r.db.Create(participant).Error
}

func (r *chatRepository) GetParticipants(conversationID uuid.UUID) ([]models.Participant, error) {
	var participants []models.Participant
	err := r.db.Where("conversation_id = ? AND is_active = ?", conversationID, true).
		Find(&participants).Error
	return participants, err
}

func (r *chatRepository) GetParticipant(conversationID, userID uuid.UUID) (*models.Participant, error) {
	var participant models.Participant
	err := r.db.Where(whereConvUser, conversationID, userID).
		First(&participant).Error
	if err != nil {
		return nil, err
	}
	return &participant, nil
}

func (r *chatRepository) UpdateLastRead(conversationID, userID uuid.UUID, timestamp time.Time) error {
	return r.db.Model(&models.Participant{}).
		Where(whereConvUser, conversationID, userID).
		Updates(map[string]interface{}{
			"last_read_at": timestamp,
			"unread_count": 0,
		}).Error
}

func (r *chatRepository) UpdateUnreadCount(conversationID, userID uuid.UUID, count int) error {
	return r.db.Model(&models.Participant{}).
		Where(whereConvUser, conversationID, userID).
		Update("unread_count", count).Error
}

func (r *chatRepository) IncrementUnreadCount(conversationID, userID uuid.UUID) error {
	return r.db.Exec(
		"UPDATE participants SET unread_count = unread_count + 1 WHERE conversation_id = ? AND user_id = ?",
		conversationID, userID,
	).Error
}

func (r *chatRepository) RemoveParticipant(conversationID, userID uuid.UUID) error {
	return r.db.Model(&models.Participant{}).
		Where(whereConvUser, conversationID, userID).
		Update("is_active", false).Error
}

func (r *chatRepository) CreateMessage(message *models.Message) error {
	return r.db.Create(message).Error
}

func (r *chatRepository) GetMessageByID(messageID uuid.UUID) (*models.Message, error) {
	var message models.Message
	err := r.db.First(&message, whereID, messageID).Error
	if err != nil {
		return nil, err
	}
	return &message, nil
}

func (r *chatRepository) GetMessages(conversationID uuid.UUID, limit, offset int) ([]models.Message, error) {
	var messages []models.Message
	err := r.db.Where("conversation_id = ? AND is_deleted = ?", conversationID, false).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Preload("ReplyTo").
		Find(&messages).Error

	// Reverse to get chronological order
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}

	return messages, err
}

func (r *chatRepository) UpdateMessageStatus(messageID uuid.UUID, status models.MessageStatus) error {
	return r.db.Model(&models.Message{}).
		Where(whereID, messageID).
		Update("status", status).Error
}

func (r *chatRepository) UpdateMessage(messageID uuid.UUID, content string) error {
	return r.db.Model(&models.Message{}).
		Where(whereID, messageID).
		Updates(map[string]interface{}{
			"content":    content,
			"is_edited":  true,
			"updated_at": time.Now(),
		}).Error
}

func (r *chatRepository) UpdateParticipantRole(conversationID, userID uuid.UUID, role string) error {
	return r.db.Model(&models.Participant{}).
		Where(whereConvUser, conversationID, userID).
		Update("role", role).Error
}

func (r *chatRepository) DeleteMessage(messageID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&models.Message{}).
		Where(whereID, messageID).
		Updates(map[string]interface{}{
			"is_deleted": true,
			"deleted_at": now,
			"content":    "[Message deleted]",
		}).Error
}
