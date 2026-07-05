package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type MessageType string

const (
	MessageTypeText  MessageType = "text"
	MessageTypeImage MessageType = "image"
	MessageTypeFile  MessageType = "file"
	MessageTypeAudio MessageType = "audio"
	MessageTypeVideo MessageType = "video"
)

type MessageStatus string

const (
	MessageStatusSent      MessageStatus = "sent"
	MessageStatusDelivered MessageStatus = "delivered"
	MessageStatusRead      MessageStatus = "read"
	MessageStatusFailed    MessageStatus = "failed"
)

type Message struct {
	ID             uuid.UUID     `gorm:"type:uuid;primaryKey" json:"id"`
	ConversationID uuid.UUID     `gorm:"type:uuid;not null;index" json:"conversation_id"`
	SenderID       uuid.UUID     `gorm:"type:uuid;not null;index" json:"sender_id"`
	Content        string        `gorm:"type:text;not null" json:"content"`
	MessageType    MessageType   `gorm:"type:varchar(20);default:'text'" json:"message_type"`
	Status         MessageStatus `gorm:"type:varchar(20);default:'sent'" json:"status"`
	MediaURL       *string       `gorm:"type:varchar(500)" json:"media_url,omitempty"` // For images/files
	ReplyToID      *uuid.UUID    `gorm:"type:uuid" json:"reply_to_id,omitempty"`       // For replies
	IsEdited       bool          `gorm:"default:false" json:"is_edited"`
	IsDeleted      bool          `gorm:"default:false" json:"is_deleted"`
	DeletedAt      *time.Time    `json:"deleted_at,omitempty"`
	CreatedAt      time.Time     `gorm:"index" json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`

	Conversation Conversation `gorm:"foreignKey:ConversationID" json:"-"`
	ReplyTo      *Message     `gorm:"foreignKey:ReplyToID" json:"reply_to,omitempty"`
}

func (m *Message) BeforeCreate(tx *gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}
