package repository

import (
	"errors"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/models"
	"gorm.io/gorm"
)

// ContactRepository handles contact database operations
type ContactRepository interface {
	CreateContact(contact *models.Contact) error
	GetContact(userID, contactID uuid.UUID) (*models.Contact, error)
	GetContacts(userID uuid.UUID, status models.ContactStatus) ([]models.Contact, error)
	GetAllContacts(userID uuid.UUID) ([]models.Contact, error)
	UpdateContactStatus(userID, contactID uuid.UUID, status models.ContactStatus) error
	DeleteContact(userID, contactID uuid.UUID) error
	IsContact(userID, contactID uuid.UUID) (bool, error)
	IsBlocked(userID, contactID uuid.UUID) (bool, error)
	GetPendingRequests(userID uuid.UUID) ([]models.Contact, error)
	GetSentRequests(userID uuid.UUID) ([]models.Contact, error)
	// WithTx returns a repository scoped to the given transaction.
	WithTx(tx *gorm.DB) ContactRepository
}

const (
	whereUserContact = "user_id = ? AND contact_id = ?"
	whereUserID      = "user_id = ?"
)

type contactRepository struct {
	db *gorm.DB
}

// NewContactRepository creates a new contact repository
func NewContactRepository(db *gorm.DB) ContactRepository {
	return &contactRepository{db: db}
}

func (r *contactRepository) WithTx(tx *gorm.DB) ContactRepository {
	return &contactRepository{db: tx}
}

// CreateContact creates a new contact relationship
func (r *contactRepository) CreateContact(contact *models.Contact) error {
	return r.db.Create(contact).Error
}

// GetContact gets a specific contact relationship
func (r *contactRepository) GetContact(userID, contactID uuid.UUID) (*models.Contact, error) {
	var contact models.Contact
	err := r.db.Where(whereUserContact, userID, contactID).First(&contact).Error
	return &contact, err
}

// GetContacts gets all contacts with a specific status
func (r *contactRepository) GetContacts(userID uuid.UUID, status models.ContactStatus) ([]models.Contact, error) {
	var contacts []models.Contact
	err := r.db.
		Preload("ContactProfile").
		Where("user_id = ? AND status = ?", userID, status).
		Find(&contacts).Error
	return contacts, err
}

// GetAllContacts gets all contacts (excluding blocked)
func (r *contactRepository) GetAllContacts(userID uuid.UUID) ([]models.Contact, error) {
	var contacts []models.Contact
	err := r.db.
		Preload("ContactProfile").
		Where("user_id = ? AND status != ?", userID, models.ContactStatusBlocked).
		Find(&contacts).Error
	return contacts, err
}

// UpdateContactStatus updates the status of a contact
func (r *contactRepository) UpdateContactStatus(userID, contactID uuid.UUID, status models.ContactStatus) error {
	return r.db.Model(&models.Contact{}).
		Where(whereUserContact, userID, contactID).
		Update("status", status).Error
}

// DeleteContact deletes a contact relationship
func (r *contactRepository) DeleteContact(userID, contactID uuid.UUID) error {
	return r.db.Where(whereUserContact, userID, contactID).
		Delete(&models.Contact{}).Error
}

// IsContact checks if two users are contacts (accepted status)
func (r *contactRepository) IsContact(userID, contactID uuid.UUID) (bool, error) {
	var count int64
	err := r.db.Model(&models.Contact{}).
		Where("user_id = ? AND contact_id = ? AND status = ?", userID, contactID, models.ContactStatusAccepted).
		Count(&count).Error
	return count > 0, err
}

// IsBlocked checks if a user has blocked another user
func (r *contactRepository) IsBlocked(userID, contactID uuid.UUID) (bool, error) {
	var count int64
	err := r.db.Model(&models.Contact{}).
		Where("user_id = ? AND contact_id = ? AND status = ?", userID, contactID, models.ContactStatusBlocked).
		Count(&count).Error
	return count > 0, err
}

// GetPendingRequests gets all pending contact requests received by the user
func (r *contactRepository) GetPendingRequests(userID uuid.UUID) ([]models.Contact, error) {
	var contacts []models.Contact
	// Get requests where this user is the contactID (received requests)
	err := r.db.
		Preload("ContactProfile").
		Where("contact_id = ? AND status = ?", userID, models.ContactStatusPending).
		Find(&contacts).Error
	return contacts, err
}

// GetSentRequests gets all contact requests sent by the user
func (r *contactRepository) GetSentRequests(userID uuid.UUID) ([]models.Contact, error) {
	var contacts []models.Contact
	err := r.db.
		Preload("ContactProfile").
		Where("user_id = ? AND status = ?", userID, models.ContactStatusPending).
		Find(&contacts).Error
	return contacts, err
}

// SettingsRepository handles user settings database operations
type SettingsRepository interface {
	CreateSettings(settings *models.UserSettings) error
	GetSettings(userID uuid.UUID) (*models.UserSettings, error)
	UpdateSettings(userID uuid.UUID, updates map[string]interface{}) error
	CreatePrivacySettings(settings *models.PrivacySettings) error
	GetPrivacySettings(userID uuid.UUID) (*models.PrivacySettings, error)
	UpdatePrivacySettings(userID uuid.UUID, updates map[string]interface{}) error
}

type settingsRepository struct {
	db *gorm.DB
}

// NewSettingsRepository creates a new settings repository
func NewSettingsRepository(db *gorm.DB) SettingsRepository {
	return &settingsRepository{db: db}
}

// CreateSettings creates default user settings
func (r *settingsRepository) CreateSettings(settings *models.UserSettings) error {
	return r.db.Create(settings).Error
}

// GetSettings gets user settings
func (r *settingsRepository) GetSettings(userID uuid.UUID) (*models.UserSettings, error) {
	var settings models.UserSettings
	err := r.db.Where(whereUserID, userID).First(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Create default settings if not found
		settings = models.UserSettings{
			UserID:                userID,
			NotificationsEnabled:  true,
			EmailNotifications:    true,
			PushNotifications:     true,
			MessageSoundEnabled:   true,
			ShowReadReceipts:      true,
			ShowTypingIndicator:   true,
			ShowOnlineStatus:      true,
			ShowLastSeen:          true,
			Theme:                 "light",
			Language:              "en",
			Timezone:              "UTC",
			MessagePreviewEnabled: true,
			GroupInvitesEnabled:   true,
		}
		if err := r.db.Create(&settings).Error; err != nil {
			return nil, err
		}
	}
	return &settings, nil
}

// UpdateSettings updates user settings
func (r *settingsRepository) UpdateSettings(userID uuid.UUID, updates map[string]interface{}) error {
	return r.db.Model(&models.UserSettings{}).
		Where(whereUserID, userID).
		Updates(updates).Error
}

// CreatePrivacySettings creates default privacy settings
func (r *settingsRepository) CreatePrivacySettings(settings *models.PrivacySettings) error {
	return r.db.Create(settings).Error
}

// GetPrivacySettings gets user privacy settings
func (r *settingsRepository) GetPrivacySettings(userID uuid.UUID) (*models.PrivacySettings, error) {
	var settings models.PrivacySettings
	err := r.db.Where(whereUserID, userID).First(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Create default privacy settings if not found
		settings = models.PrivacySettings{
			UserID:                 userID,
			ProfileVisibility:      "everyone",
			LastSeenVisibility:     "everyone",
			OnlineStatusVisibility: "everyone",
			WhoCanMessageMe:        "everyone",
			WhoCanAddToGroups:      "everyone",
			ReadReceiptsEnabled:    true,
			BlockedUsersOnly:       false,
		}
		if err := r.db.Create(&settings).Error; err != nil {
			return nil, err
		}
	}
	return &settings, nil
}

// UpdatePrivacySettings updates user privacy settings
func (r *settingsRepository) UpdatePrivacySettings(userID uuid.UUID, updates map[string]interface{}) error {
	return r.db.Model(&models.PrivacySettings{}).
		Where(whereUserID, userID).
		Updates(updates).Error
}
