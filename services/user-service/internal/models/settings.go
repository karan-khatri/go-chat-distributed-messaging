package models

import (
	"time"

	"github.com/google/uuid"
)

// UserSettings represents user preferences and settings
type UserSettings struct {
	ID                    uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	UserID                uuid.UUID `gorm:"type:uuid;not null;unique;index" json:"user_id"`
	NotificationsEnabled  bool      `gorm:"default:true" json:"notifications_enabled"`
	EmailNotifications    bool      `gorm:"default:true" json:"email_notifications"`
	PushNotifications     bool      `gorm:"default:true" json:"push_notifications"`
	MessageSoundEnabled   bool      `gorm:"default:true" json:"message_sound_enabled"`
	ShowReadReceipts      bool      `gorm:"default:true" json:"show_read_receipts"`
	ShowTypingIndicator   bool      `gorm:"default:true" json:"show_typing_indicator"`
	ShowOnlineStatus      bool      `gorm:"default:true" json:"show_online_status"`
	ShowLastSeen          bool      `gorm:"default:true" json:"show_last_seen"`
	Theme                 string    `gorm:"type:varchar(20);default:'light'" json:"theme"` // light, dark, auto
	Language              string    `gorm:"type:varchar(10);default:'en'" json:"language"`
	Timezone              string    `gorm:"type:varchar(50);default:'UTC'" json:"timezone"`
	MessagePreviewEnabled bool      `gorm:"default:true" json:"message_preview_enabled"`
	GroupInvitesEnabled   bool      `gorm:"default:true" json:"group_invites_enabled"`
	CreatedAt             time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt             time.Time `gorm:"not null" json:"updated_at"`
}

// TableName specifies the table name for UserSettings
func (UserSettings) TableName() string {
	return "user_settings"
}

// PrivacySettings represents user privacy preferences
type PrivacySettings struct {
	ID                     uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	UserID                 uuid.UUID `gorm:"type:uuid;not null;unique;index" json:"user_id"`
	ProfileVisibility      string    `gorm:"type:varchar(20);default:'everyone'" json:"profile_visibility"`       // everyone, contacts, nobody
	LastSeenVisibility     string    `gorm:"type:varchar(20);default:'everyone'" json:"last_seen_visibility"`     // everyone, contacts, nobody
	OnlineStatusVisibility string    `gorm:"type:varchar(20);default:'everyone'" json:"online_status_visibility"` // everyone, contacts, nobody
	WhoCanMessageMe        string    `gorm:"type:varchar(20);default:'everyone'" json:"who_can_message_me"`       // everyone, contacts
	WhoCanAddToGroups      string    `gorm:"type:varchar(20);default:'everyone'" json:"who_can_add_to_groups"`    // everyone, contacts
	ReadReceiptsEnabled    bool      `gorm:"default:true" json:"read_receipts_enabled"`
	BlockedUsersOnly       bool      `gorm:"default:false" json:"blocked_users_only"`
	CreatedAt              time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt              time.Time `gorm:"not null" json:"updated_at"`
}

// TableName specifies the table name for PrivacySettings
func (PrivacySettings) TableName() string {
	return "privacy_settings"
}
