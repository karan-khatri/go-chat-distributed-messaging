package repository

import (
	"errors"

	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/notification-service/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxNotifications = 100

type NotificationRepository interface {
	Save(n *models.Notification) error
	List(userID string) ([]*models.Notification, error)
	MarkRead(userID, notificationID string) error
	Delete(userID, notificationID string) error
	GetPreferences(userID string) (*models.NotificationPreferences, error)
	UpsertPreferences(prefs *models.NotificationPreferences) error
}

type pgNotificationRepo struct {
	db *gorm.DB
}

type noopNotificationRepo struct{}

func (noopNotificationRepo) Save(_ *models.Notification) error                              { return nil }
func (noopNotificationRepo) List(_ string) ([]*models.Notification, error)                  { return nil, nil }
func (noopNotificationRepo) MarkRead(_, _ string) error                                     { return nil }
func (noopNotificationRepo) Delete(_, _ string) error                                       { return nil }
func (noopNotificationRepo) GetPreferences(_ string) (*models.NotificationPreferences, error) { return nil, nil }
func (noopNotificationRepo) UpsertPreferences(_ *models.NotificationPreferences) error      { return nil }

// NewNotificationRepository returns a Postgres-backed repo, or a no-op if db is nil.
func NewNotificationRepository(db *gorm.DB) NotificationRepository {
	if db == nil {
		return noopNotificationRepo{}
	}
	return &pgNotificationRepo{db: db}
}

func (r *pgNotificationRepo) Save(n *models.Notification) error {
	if err := r.db.Create(n).Error; err != nil {
		return err
	}
	// Prune oldest notifications beyond the per-user cap to keep the table bounded.
	r.db.Exec(`
		DELETE FROM notifications
		WHERE user_id = ? AND id NOT IN (
			SELECT id FROM notifications WHERE user_id = ?
			ORDER BY created_at DESC LIMIT ?
		)`, n.UserID, n.UserID, maxNotifications)
	return nil
}

func (r *pgNotificationRepo) List(userID string) ([]*models.Notification, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, errors.New("invalid user ID")
	}
	var notifications []*models.Notification
	if err := r.db.
		Where("user_id = ?", uid).
		Order("created_at DESC").
		Limit(maxNotifications).
		Find(&notifications).Error; err != nil {
		return nil, err
	}
	return notifications, nil
}

func (r *pgNotificationRepo) MarkRead(userID, notificationID string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return errors.New("invalid user ID")
	}
	nid, err := uuid.Parse(notificationID)
	if err != nil {
		return errors.New("invalid notification ID")
	}
	return r.db.Model(&models.Notification{}).
		Where("id = ? AND user_id = ?", nid, uid).
		Update("read", true).Error
}

func (r *pgNotificationRepo) Delete(userID, notificationID string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return errors.New("invalid user ID")
	}
	nid, err := uuid.Parse(notificationID)
	if err != nil {
		return errors.New("invalid notification ID")
	}
	return r.db.
		Where("id = ? AND user_id = ?", nid, uid).
		Delete(&models.Notification{}).Error
}

func (r *pgNotificationRepo) GetPreferences(userID string) (*models.NotificationPreferences, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, errors.New("invalid user ID")
	}
	var prefs models.NotificationPreferences
	if err := r.db.Where("user_id = ?", uid).First(&prefs).Error; err != nil {
		return nil, err
	}
	return &prefs, nil
}

func (r *pgNotificationRepo) UpsertPreferences(prefs *models.NotificationPreferences) error {
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"message_notifications",
			"contact_request_notifications",
			"contact_accepted_notifications",
			"email_notifications",
			"updated_at",
		}),
	}).Create(prefs).Error
}
