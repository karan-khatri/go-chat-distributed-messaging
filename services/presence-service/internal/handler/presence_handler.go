package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/presence-service/internal/models"
	"github.com/karan-khatri/chat-app/presence-service/internal/service"
	"github.com/karan-khatri/chat-app/presence-service/pkg/websocket"
	"github.com/sirupsen/logrus"
)

const (
	errMissingUserID    = "Missing user_id in context"
	errInvalidUserID    = "Invalid user ID format"
	errUserIDNotFound   = "User ID not found"
	errInvalidRequest   = "Invalid request body"
	errFailedToGetUser  = "Failed to get presence"
	errFailedToUpdate   = "Failed to update presence"
	errInternalServer   = "Internal server error"
	errCustomMsgTooLong = "Custom message cannot exceed 256 characters"
	errNoValidIDs       = "No valid user IDs provided"
)

type PresenceHandler struct {
	service service.PresenceService
	hub     *websocket.Hub
	logger  *logrus.Logger
}

func NewPresenceHandler(service service.PresenceService, hub *websocket.Hub, logger *logrus.Logger) *PresenceHandler {
	return &PresenceHandler{
		service: service,
		hub:     hub,
		logger:  logger,
	}
}

func (h *PresenceHandler) HandleWebSocket(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		h.logger.Error(errMissingUserID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"code":    "UNAUTHORIZED",
				"message": errMissingUserID,
			},
		})
		return
	}

	userID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		h.logger.WithError(err).Error(errInvalidUserID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"code":    "UNAUTHORIZED",
				"message": errInvalidUserID,
			},
		})
		return
	}

	conn, err := websocket.Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.logger.WithError(err).Error("Failed to upgrade WebSocket")
		return
	}

	client := &websocket.Client{
		Hub:    h.hub,
		Conn:   conn,
		Send:   make(chan interface{}, 256),
		UserID: userID,
		Logger: h.logger,
	}

	h.hub.Register <- client

	if err := h.service.SetPresence(userID, models.PresenceStatusOnline, ""); err != nil {
		h.logger.WithError(err).Error("Failed to set presence online")
	} else {
		h.hub.Broadcast(map[string]interface{}{
			"type":           "presence_update",
			"user_id":        userID.String(),
			"status":         "online",
			"custom_message": "",
			"last_seen":      time.Now().UTC().Format(time.RFC3339),
		})
	}

	h.logger.WithFields(logrus.Fields{
		"user_id": userID,
		"event":   "connected",
	}).Info("User connected")

	go client.WritePump()
	go client.ReadPump()
}

func (h *PresenceHandler) SetStatus(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		h.logger.Error(errMissingUserID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"code":    "UNAUTHORIZED",
				"message": errUserIDNotFound,
			},
		})
		return
	}

	userID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		h.logger.WithError(err).Error(errInvalidUserID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"code":    "UNAUTHORIZED",
				"message": errInvalidUserID,
			},
		})
		return
	}

	var req models.SetStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": errInvalidRequest,
				"details": err.Error(),
			},
		})
		return
	}

	if len(req.CustomMessage) > 256 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": errCustomMsgTooLong,
			},
		})
		return
	}

	if err := h.service.SetPresence(userID, req.Status, req.CustomMessage); err != nil {
		h.logger.WithError(err).Error("Failed to set presence")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to update presence",
			},
		})
		return
	}

	// Broadcast the change to all connected WebSocket clients so other users
	// see the updated status immediately without waiting for a WS reconnect.
	h.hub.Broadcast(map[string]interface{}{
		"type":           "presence_update",
		"user_id":        userID.String(),
		"status":         string(req.Status),
		"custom_message": req.CustomMessage,
		"last_seen":      time.Now().UTC().Format(time.RFC3339),
	})

	h.logger.WithFields(logrus.Fields{
		"user_id": userID,
		"status":  req.Status,
	}).Info("Presence status updated")

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Status updated",
	})
}

func (h *PresenceHandler) GetPresence(c *gin.Context) {
	userIDStr := c.Param("id")
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid user ID",
			},
		})
		return
	}

	presence, err := h.service.GetPresence(userID)
	if err != nil {
		h.logger.WithError(err).Error("Failed to get presence")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve presence",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    presence,
	})
}

func (h *PresenceHandler) GetPresenceMultiple(c *gin.Context) {
	var req struct {
		UserIDs []string `json:"user_ids" binding:"required,min=1,max=100"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": errInvalidRequest,
				"details": err.Error(),
			},
		})
		return
	}

	userIDs := make([]uuid.UUID, 0, len(req.UserIDs))
	for _, id := range req.UserIDs {
		parsedID, err := uuid.Parse(id)
		if err != nil {
			h.logger.WithError(err).Warnf("Invalid UUID in batch request: %s", id)
			continue
		}
		userIDs = append(userIDs, parsedID)
	}

	if len(userIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": errNoValidIDs,
			},
		})
		return
	}

	presence, err := h.service.GetPresenceMultiple(userIDs)
	if err != nil {
		h.logger.WithError(err).Error("Failed to get presence multiple")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve presence",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    presence,
		"count":   len(presence),
	})
}

func (h *PresenceHandler) GetOnlineUsers(c *gin.Context) {
	users, err := h.service.GetOnlineUsers()
	if err != nil {
		h.logger.WithError(err).Error("Failed to get online users")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve online users",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"online_users": users,
			"count":        len(users),
		},
	})
}

func (h *PresenceHandler) Heartbeat(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		h.logger.Error(errMissingUserID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"code":    "UNAUTHORIZED",
				"message": errUserIDNotFound,
			},
		})
		return
	}

	userID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		h.logger.WithError(err).Error(errInvalidUserID)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"code":    "UNAUTHORIZED",
				"message": errInvalidUserID,
			},
		})
		return
	}

	if err := h.service.Heartbeat(userID); err != nil {
		h.logger.WithError(err).Warn("Failed to update heartbeat")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to update heartbeat",
			},
		})
		return
	}

	h.logger.WithFields(logrus.Fields{
		"user_id": userID,
	}).Debug("Heartbeat received")

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Heartbeat updated",
	})
}
