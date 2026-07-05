package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/notification-service/internal/models"
	"github.com/karan-khatri/chat-app/notification-service/internal/repository"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// User identity comes from the Gin context value "user_id" set by AuthMiddleware — never caller-supplied headers.
type NotificationHandler struct {
	repo   repository.NotificationRepository
	logger *logrus.Logger
}

func NewNotificationHandler(repo repository.NotificationRepository, logger *logrus.Logger) *NotificationHandler {
	return &NotificationHandler{repo: repo, logger: logger}
}

func (h *NotificationHandler) userID(c *gin.Context) (string, bool) {
	id := c.GetString("user_id")
	if id == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "missing or invalid token"}})
		return "", false
	}
	return id, true
}

// GET /api/v1/notifications
func (h *NotificationHandler) List(c *gin.Context) {
	userID, ok := h.userID(c)
	if !ok {
		return
	}
	notifications, err := h.repo.List(userID)
	if err != nil {
		h.logger.WithError(err).Error("Failed to list notifications")
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to retrieve notifications"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": notifications, "count": len(notifications)})
}

// POST /api/v1/notifications/:id/read
func (h *NotificationHandler) MarkRead(c *gin.Context) {
	userID, ok := h.userID(c)
	if !ok {
		return
	}
	notifID := c.Param("id")
	if err := h.repo.MarkRead(userID, notifID); err != nil {
		h.logger.WithError(err).Error("Failed to mark notification as read")
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to update notification"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GET /api/v1/notifications/preferences
func (h *NotificationHandler) GetPreferences(c *gin.Context) {
	userIDStr, ok := h.userID(c)
	if !ok {
		return
	}
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "Invalid user ID"}})
		return
	}
	prefs, err := h.repo.GetPreferences(userIDStr)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			prefs = models.DefaultPreferences(uid)
		} else {
			h.logger.WithError(err).Error("Failed to get notification preferences")
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to retrieve preferences"}})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": prefs})
}

// PUT /api/v1/notifications/preferences
func (h *NotificationHandler) UpdatePreferences(c *gin.Context) {
	userIDStr, ok := h.userID(c)
	if !ok {
		return
	}
	uid, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "Invalid user ID"}})
		return
	}

	var req struct {
		MessageNotifications         *bool `json:"message_notifications"`
		ContactRequestNotifications  *bool `json:"contact_request_notifications"`
		ContactAcceptedNotifications *bool `json:"contact_accepted_notifications"`
		EmailNotifications           *bool `json:"email_notifications"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid request body"}})
		return
	}

	prefs, err := h.repo.GetPreferences(userIDStr)
	if err != nil {
		prefs = models.DefaultPreferences(uid)
	}

	if req.MessageNotifications != nil {
		prefs.MessageNotifications = *req.MessageNotifications
	}
	if req.ContactRequestNotifications != nil {
		prefs.ContactRequestNotifications = *req.ContactRequestNotifications
	}
	if req.ContactAcceptedNotifications != nil {
		prefs.ContactAcceptedNotifications = *req.ContactAcceptedNotifications
	}
	if req.EmailNotifications != nil {
		prefs.EmailNotifications = *req.EmailNotifications
	}
	prefs.UpdatedAt = time.Now().UTC()

	if err := h.repo.UpsertPreferences(prefs); err != nil {
		h.logger.WithError(err).Error("Failed to update notification preferences")
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to update preferences"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": prefs})
}

// DELETE /api/v1/notifications/:id
func (h *NotificationHandler) Delete(c *gin.Context) {
	userID, ok := h.userID(c)
	if !ok {
		return
	}
	notifID := c.Param("id")
	if err := h.repo.Delete(userID, notifID); err != nil {
		h.logger.WithError(err).Error("Failed to delete notification")
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to delete notification"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
