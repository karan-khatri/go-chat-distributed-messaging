package repository

import (
	"time"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/models"
	"gorm.io/gorm"
)

// UserRepository handles database operations for user profiles
type UserRepository interface {
	CreateProfile(profile *models.UserProfile) error
	GetProfileByID(userID uuid.UUID) (*models.UserProfile, error)
	GetProfileByUserID(userID uuid.UUID) (*models.UserProfile, error)
	GetProfileByUsername(username string) (*models.UserProfile, error)
	UpdateProfile(profile *models.UserProfile) error
	DeleteProfile(userID uuid.UUID) error
	UpdateLastSeen(userID uuid.UUID) error
	SearchProfiles(query string, limit int) ([]*models.UserProfile, error)
}

type userRepository struct {
	db *gorm.DB
}

// NewUserRepository creates a new user repository
func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) CreateProfile(profile *models.UserProfile) error {
	return r.db.Create(profile).Error
}

func (r *userRepository) GetProfileByID(userID uuid.UUID) (*models.UserProfile, error) {
	var profile models.UserProfile
	err := r.db.Where("user_id = ?", userID).First(&profile).Error
	if err != nil {
		return nil, err
	}
	return &profile, nil
}

func (r *userRepository) GetProfileByUserID(userID uuid.UUID) (*models.UserProfile, error) {
	return r.GetProfileByID(userID)
}

func (r *userRepository) GetProfileByUsername(username string) (*models.UserProfile, error) {
	var profile models.UserProfile
	err := r.db.Where("username = ?", username).First(&profile).Error
	if err != nil {
		return nil, err
	}
	return &profile, nil
}

func (r *userRepository) UpdateProfile(profile *models.UserProfile) error {
	return r.db.Save(profile).Error
}

func (r *userRepository) DeleteProfile(userID uuid.UUID) error {
	return r.db.Where("user_id = ?", userID).Delete(&models.UserProfile{}).Error
}

func (r *userRepository) UpdateLastSeen(userID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&models.UserProfile{}).Where("user_id = ?", userID).Update("last_seen_at", now).Error
}

func (r *userRepository) SearchProfiles(query string, limit int) ([]*models.UserProfile, error) {
	var profiles []*models.UserProfile
	err := r.db.Where("username ILIKE ? OR first_name ILIKE ? OR last_name ILIKE ?",
		"%"+query+"%", "%"+query+"%", "%"+query+"%").
		Limit(limit).
		Find(&profiles).Error
	return profiles, err
}
