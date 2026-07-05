package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type NotificationType string

const (
	TypeNewMessage      NotificationType = "new_message"
	TypeContactRequest  NotificationType = "contact_request"
	TypeContactAccepted NotificationType = "contact_accepted"
)

// Notification is a single in-app notification persisted in Postgres.
type Notification struct {
	ID        uuid.UUID        `gorm:"type:uuid;primaryKey" json:"id"`
	UserID    uuid.UUID        `gorm:"type:uuid;not null;index" json:"user_id"`
	Type      NotificationType `gorm:"type:varchar(50);not null" json:"type"`
	Title     string           `gorm:"type:varchar(255);not null" json:"title"`
	Body      string           `gorm:"type:text;not null" json:"body"`
	Read      bool             `gorm:"default:false" json:"read"`
	Data      map[string]string `gorm:"serializer:json" json:"data,omitempty"`
	CreatedAt time.Time        `gorm:"index" json:"created_at"`
}

func (n *Notification) BeforeCreate(tx *gorm.DB) error {
	if n.ID == uuid.Nil {
		n.ID = uuid.New()
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now().UTC()
	}
	return nil
}

// NotificationPreferences stores per-user notification opt-in settings.
type NotificationPreferences struct {
	UserID                       uuid.UUID `gorm:"type:uuid;primaryKey" json:"user_id"`
	MessageNotifications         bool      `gorm:"default:true" json:"message_notifications"`
	ContactRequestNotifications  bool      `gorm:"default:true" json:"contact_request_notifications"`
	ContactAcceptedNotifications bool      `gorm:"default:true" json:"contact_accepted_notifications"`
	EmailNotifications           bool      `gorm:"default:false" json:"email_notifications"`
	UpdatedAt                    time.Time `json:"updated_at"`
}

// DefaultPreferences returns sensible defaults for a user who has never saved preferences.
func DefaultPreferences(userID uuid.UUID) *NotificationPreferences {
	return &NotificationPreferences{
		UserID:                       userID,
		MessageNotifications:         true,
		ContactRequestNotifications:  true,
		ContactAcceptedNotifications: true,
		EmailNotifications:           false,
		UpdatedAt:                    time.Now().UTC(),
	}
}
