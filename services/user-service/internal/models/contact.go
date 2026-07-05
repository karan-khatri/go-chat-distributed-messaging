package models

import (
	"time"

	"github.com/google/uuid"
)

// ContactStatus represents the status of a contact relationship
type ContactStatus string

const (
	ContactStatusPending  ContactStatus = "pending"  // Contact request sent
	ContactStatusAccepted ContactStatus = "accepted" // Contact request accepted
	ContactStatusBlocked  ContactStatus = "blocked"  // User blocked
)

// Contact represents a contact/friend relationship between users
type Contact struct {
	ID        uuid.UUID     `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	UserID    uuid.UUID     `gorm:"type:uuid;not null;uniqueIndex:idx_user_contact;index:idx_contacts_user_id" json:"user_id"`
	ContactID uuid.UUID     `gorm:"type:uuid;not null;uniqueIndex:idx_user_contact;index:idx_contacts_contact_id" json:"contact_id"`
	Status    ContactStatus `gorm:"type:varchar(20);not null;default:'pending'" json:"status"`
	CreatedAt time.Time     `gorm:"not null" json:"created_at"`
	UpdatedAt time.Time     `gorm:"not null" json:"updated_at"`

	// ContactProfile for preloading - GORM creates FK: contacts.contact_id -> user_profiles.user_id
	ContactProfile *UserProfile `gorm:"foreignKey:ContactID;references:UserID;constraint:OnDelete:CASCADE" json:"contact_profile,omitempty"`
}

// TableName specifies the table name for Contact
func (Contact) TableName() string {
	return "contacts"
}
