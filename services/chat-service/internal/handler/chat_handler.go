package handler

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/karan-khatri/chat-app/chat-service/internal/models"
	"github.com/karan-khatri/chat-app/chat-service/internal/service"
	ws "github.com/karan-khatri/chat-app/chat-service/pkg/websocket"
	"github.com/sirupsen/logrus"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     checkOrigin,
}

// checkOrigin validates the WebSocket request origin against CORS_ALLOWED_ORIGINS.
// When the env var is empty, all origins are allowed (development default).
func checkOrigin(r *http.Request) bool {
	allowed := os.Getenv("CORS_ALLOWED_ORIGINS")
	if allowed == "" || allowed == "*" {
		return true
	}
	origin := r.Header.Get("Origin")
	for _, o := range strings.Split(allowed, ",") {
		if strings.TrimSpace(o) == origin {
			return true
		}
	}
	return false
}

type ChatHandler struct {
	service service.ChatService
	hub     *ws.Hub
	logger  *logrus.Logger
}

func NewChatHandler(service service.ChatService, hub *ws.Hub, logger *logrus.Logger) *ChatHandler {
	return &ChatHandler{
		service: service,
		hub:     hub,
		logger:  logger,
	}
}

type CreateConversationRequest struct {
	Type           string      `json:"type" binding:"required,oneof=direct group"`
	RecipientID    *uuid.UUID  `json:"recipient_id,omitempty"`    // For direct messages
	Name           *string     `json:"name,omitempty"`            // For group chats
	ParticipantIDs []uuid.UUID `json:"participant_ids,omitempty"` // For group chats
}

type SendMessageRequest struct {
	Content     string     `json:"content" binding:"required,max=4096"`
	MessageType string     `json:"message_type" binding:"omitempty,oneof=text image file audio video"`
	ReplyToID   *uuid.UUID `json:"reply_to_id,omitempty"`
}

type EditMessageRequest struct {
	Content string `json:"content" binding:"required,max=4096"`
}

type UpdateParticipantRoleRequest struct {
	Role string `json:"role" binding:"required,oneof=admin member"`
}

func (h *ChatHandler) CreateConversation(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req CreateConversationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.WithFields(logrus.Fields{
			"error":   err.Error(),
			"user_id": userID,
		}).Warn("Invalid create conversation request")

		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid request body",
				"details": err.Error(),
			},
		})
		return
	}

	var conversation *models.Conversation
	var err error

	if req.Type == "direct" {
		if req.RecipientID == nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code":    "BAD_REQUEST",
					"message": "recipient_id is required for direct conversations",
				},
			})
			return
		}

		conversation, err = h.service.CreateDirectConversation(userID, *req.RecipientID)
	} else {
		if req.Name == nil || len(req.ParticipantIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code":    "BAD_REQUEST",
					"message": "name and participant_ids are required for group conversations",
				},
			})
			return
		}

		conversation, err = h.service.CreateGroupConversation(userID, *req.Name, req.ParticipantIDs)
	}

	if err != nil {
		status := http.StatusInternalServerError
		code := "INTERNAL_SERVER_ERROR"
		if errors.Is(err, service.ErrGroupTooLarge) || errors.Is(err, service.ErrInvalidParticipants) ||
			strings.Contains(err.Error(), "participants") ||
			strings.Contains(err.Error(), "already exists") ||
			strings.Contains(err.Error(), "limited to") {
			status = http.StatusBadRequest
			code = "BAD_REQUEST"
		}
		h.logger.WithFields(logrus.Fields{
			"error":   err.Error(),
			"user_id": userID,
			"type":    req.Type,
		}).Error("Failed to create conversation")
		c.JSON(status, gin.H{
			"error": gin.H{
				"code":    code,
				"message": err.Error(),
			},
		})
		return
	}

	h.logger.WithFields(logrus.Fields{
		"conversation_id": conversation.ID,
		"type":            conversation.Type,
		"user_id":         userID,
	}).Info("Conversation created")

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    conversation,
	})
}

func (h *ChatHandler) GetConversations(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	conversations, err := h.service.GetUserConversations(userID)
	if err != nil {
		h.logger.WithFields(logrus.Fields{
			"error":   err.Error(),
			"user_id": userID,
		}).Error("Failed to get conversations")

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve conversations",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    conversations,
	})
}

func (h *ChatHandler) GetConversation(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	conversationIDStr := c.Param("id")
	conversationID, err := uuid.Parse(conversationIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid conversation ID",
			},
		})
		return
	}

	conversation, err := h.service.GetConversation(conversationID, userID)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{
			"error": gin.H{
				"code":    "FORBIDDEN",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    conversation,
	})
}

func (h *ChatHandler) GetMessages(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	conversationIDStr := c.Param("id")
	conversationID, err := uuid.Parse(conversationIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid conversation ID",
			},
		})
		return
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	messages, err := h.service.GetMessages(conversationID, userID, limit, offset)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{
			"error": gin.H{
				"code":    "FORBIDDEN",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    messages,
	})
}

func (h *ChatHandler) SendMessage(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	conversationIDStr := c.Param("id")
	conversationID, err := uuid.Parse(conversationIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid conversation ID",
			},
		})
		return
	}

	var req SendMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid request body",
				"details": err.Error(),
			},
		})
		return
	}

	messageType := models.MessageTypeText
	if req.MessageType != "" {
		messageType = models.MessageType(req.MessageType)
	}

	message, err := h.service.SendMessage(conversationID, userID, req.Content, messageType, req.ReplyToID)
	if err != nil {
		h.logger.WithFields(logrus.Fields{
			"error":           err.Error(),
			"user_id":         userID,
			"conversation_id": conversationID,
		}).Error("Failed to send message")

		c.JSON(http.StatusForbidden, gin.H{
			"error": gin.H{
				"code":    "FORBIDDEN",
				"message": err.Error(),
			},
		})
		return
	}

	// Fan-out the new message to all participants over WebSocket.
	// DispatchMessage routes through the Redis stream so every hub instance
	// (across all pods) delivers it — not just the one handling this request.
	participants, err := h.service.GetParticipants(conversationID)
	if err == nil {
		wsMessage := ws.WSMessage{
			Type:           ws.TypeMessage,
			ConversationID: conversationID,
			MessageID:      message.ID,
			SenderID:       userID,
			Content:        message.Content,
			MessageTypeVal: string(message.MessageType),
			ReplyToID:      message.ReplyToID,
			CreatedAt:      message.CreatedAt,
		}

		participantIDs := make([]uuid.UUID, 0, len(participants))
		for _, p := range participants {
			participantIDs = append(participantIDs, p.UserID)
		}

		h.hub.DispatchMessage(ws.BroadcastMessage{
			Message:    wsMessage,
			SenderID:   userID,
			Recipients: participantIDs,
		})

		h.logger.WithFields(logrus.Fields{
			"message_id":      message.ID,
			"conversation_id": conversationID,
			"sender_id":       userID,
			"recipients":      len(participantIDs),
		}).Info("Message sent and dispatched to WebSocket stream")
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    message,
	})
}

// EditMessage updates the content of a message. Only the sender may edit their own messages.
func (h *ChatHandler) EditMessage(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	messageID, err := uuid.Parse(c.Param("msg_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid message ID"},
		})
		return
	}

	var req EditMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": err.Error()},
		})
		return
	}

	msg, err := h.service.EditMessage(messageID, userID, req.Content)
	if err != nil {
		status := http.StatusForbidden
		if errors.Is(err, service.ErrMessageNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{
			"error": gin.H{"code": "FORBIDDEN", "message": err.Error()},
		})
		return
	}

	if participants, pErr := h.service.GetParticipants(msg.ConversationID); pErr == nil {
		participantIDs := make([]uuid.UUID, 0, len(participants))
		for _, p := range participants {
			participantIDs = append(participantIDs, p.UserID)
		}
		h.hub.DispatchMessage(ws.BroadcastMessage{
			Message: ws.WSMessage{
				Type:           ws.TypeMessageEdited,
				ConversationID: msg.ConversationID,
				MessageID:      msg.ID,
				SenderID:       userID,
				Content:        msg.Content,
			},
			SenderID:   userID,
			Recipients: participantIDs,
		})
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": msg})
}

// UpdateParticipantRole changes a participant's role. Caller must be a conversation admin.
func (h *ChatHandler) UpdateParticipantRole(c *gin.Context) {
	callerID, ok := parseUserID(c)
	if !ok {
		return
	}

	conversationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid conversation ID"},
		})
		return
	}

	targetID, err := uuid.Parse(c.Param("user_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid user ID"},
		})
		return
	}

	var req UpdateParticipantRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": err.Error()},
		})
		return
	}

	if err := h.service.UpdateParticipantRole(conversationID, callerID, targetID, req.Role); err != nil {
		status := http.StatusForbidden
		if errors.Is(err, service.ErrTargetNotParticipant) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{
			"error": gin.H{"code": "FORBIDDEN", "message": err.Error()},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DeleteMessage soft-deletes a message. Only the sender may delete their own messages.
func (h *ChatHandler) DeleteMessage(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	messageID, err := uuid.Parse(c.Param("msg_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid message ID"},
		})
		return
	}

	conversationID, err := h.service.DeleteMessage(messageID, userID)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrNotMessageOwner) {
			status = http.StatusForbidden
		}
		c.JSON(status, gin.H{
			"error": gin.H{"code": "FORBIDDEN", "message": err.Error()},
		})
		return
	}

	if participants, pErr := h.service.GetParticipants(conversationID); pErr == nil {
		participantIDs := make([]uuid.UUID, 0, len(participants))
		for _, p := range participants {
			participantIDs = append(participantIDs, p.UserID)
		}
		h.hub.DispatchMessage(ws.BroadcastMessage{
			Message: ws.WSMessage{
				Type:           ws.TypeMessageDeleted,
				ConversationID: conversationID,
				MessageID:      messageID,
				SenderID:       userID,
			},
			SenderID:   userID,
			Recipients: participantIDs,
		})
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *ChatHandler) MarkAsRead(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	conversationIDStr := c.Param("id")
	conversationID, err := uuid.Parse(conversationIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid conversation ID",
			},
		})
		return
	}

	if err := h.service.MarkAsRead(conversationID, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"message": "Messages marked as read",
		},
	})
}

func (h *ChatHandler) HandleWebSocket(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.logger.WithFields(logrus.Fields{
			"error":   err.Error(),
			"user_id": userID,
		}).Error("Failed to upgrade WebSocket connection")
		return
	}

	client := ws.NewClient(h.hub, conn, userID)
	h.hub.RegisterClient(client)

	h.logger.WithFields(logrus.Fields{
		"user_id": userID,
	}).Info("WebSocket connection established")

	go client.WritePump()
	go client.ReadPump()
}

// parseUserID extracts and parses the authenticated user's UUID from the Gin context.
// It writes an error response and returns false if the claim is missing or malformed.
func parseUserID(c *gin.Context) (uuid.UUID, bool) {
	raw, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "User not authenticated"}})
		return uuid.Nil, false
	}
	str, ok := raw.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Malformed authentication context"}})
		return uuid.Nil, false
	}
	id, err := uuid.Parse(str)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "Invalid user ID in token"}})
		return uuid.Nil, false
	}
	return id, true
}
