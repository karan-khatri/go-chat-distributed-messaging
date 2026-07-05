package models

import (
	"time"

	"github.com/google/uuid"
)

// PresenceStatus represents the status of a user
type PresenceStatus string

const (
	PresenceStatusOnline  PresenceStatus = "online"
	PresenceStatusOffline PresenceStatus = "offline"
	PresenceStatusAway    PresenceStatus = "away"
	PresenceStatusBusy    PresenceStatus = "busy"
)

// UserPresence represents a user's presence state
type UserPresence struct {
	UserID        uuid.UUID      `json:"user_id"`
	Status        PresenceStatus `json:"status"`
	LastSeen      time.Time      `json:"last_seen"`
	CustomMessage string         `json:"custom_message,omitempty"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

// PresenceEvent represents a presence update event
type PresenceEvent struct {
	UserID        uuid.UUID      `json:"user_id"`
	Status        PresenceStatus `json:"status"`
	Timestamp     time.Time      `json:"timestamp"`
	CustomMessage string         `json:"custom_message,omitempty"`
}

// TypingEvent represents when a user is typing
type TypingEvent struct {
	UserID         uuid.UUID `json:"user_id"`
	ConversationID uuid.UUID `json:"conversation_id"`
	IsTyping       bool      `json:"is_typing"`
	Timestamp      time.Time `json:"timestamp"`
}

// SetStatusRequest is the HTTP request to update presence status
type SetStatusRequest struct {
	Status        PresenceStatus `json:"status" binding:"required,oneof=online offline away busy"`
	CustomMessage string         `json:"custom_message,omitempty"`
}

// TypingRequest is the HTTP request for typing indicator
type TypingRequest struct {
	ConversationID uuid.UUID `json:"conversation_id" binding:"required"`
	IsTyping       bool      `json:"is_typing"`
}
