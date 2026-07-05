package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ConversationType string

const (
	ConversationTypeDirect ConversationType = "direct"
	ConversationTypeGroup  ConversationType = "group"
)

type Conversation struct {
	ID            uuid.UUID        `gorm:"type:uuid;primaryKey" json:"id"`
	Type          ConversationType `gorm:"type:varchar(20);not null" json:"type"`
	Name          *string          `gorm:"type:varchar(100)" json:"name,omitempty"`
	AvatarURL     *string          `gorm:"type:varchar(500)" json:"avatar_url,omitempty"`
	CreatedBy     uuid.UUID        `gorm:"type:uuid;not null" json:"created_by"`
	LastMessage   *string          `gorm:"type:text" json:"last_message,omitempty"`
	LastMessageAt *time.Time       `json:"last_message_at,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
	Participants  []Participant    `gorm:"foreignKey:ConversationID" json:"participants,omitempty"`
	Messages      []Message        `gorm:"foreignKey:ConversationID" json:"messages,omitempty"`
}

func (c *Conversation) BeforeCreate(tx *gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}
