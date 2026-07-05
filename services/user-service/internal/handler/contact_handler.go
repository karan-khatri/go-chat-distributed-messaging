package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/service"
	"github.com/sirupsen/logrus"
)

type ContactHandler struct {
	service service.ContactService
	logger  *logrus.Logger
}

func NewContactHandler(service service.ContactService, logger *logrus.Logger) *ContactHandler {
	return &ContactHandler{
		service: service,
		logger:  logger,
	}
}

// SendContactRequest sends a contact request
func (h *ContactHandler) SendContactRequest(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req struct {
		ContactID string `json:"contact_id" binding:"required"`
	}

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

	contactID, err := uuid.Parse(req.ContactID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid contact ID",
			},
		})
		return
	}

	if err := h.service.SendContactRequest(userID, contactID); err != nil {
		h.logger.WithFields(logrus.Fields{
			"user_id":    userID,
			"contact_id": contactID,
			"error":      err.Error(),
		}).Warn("Failed to send contact request")

		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	h.logger.WithFields(logrus.Fields{
		"user_id":    userID,
		"contact_id": contactID,
	}).Info("Contact request sent")

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Contact request sent",
	})
}

// AcceptContactRequest accepts a contact request
func (h *ContactHandler) AcceptContactRequest(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	requestorIDStr := c.Param("id")
	requestorID, err := uuid.Parse(requestorIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid requestor ID",
			},
		})
		return
	}

	if err := h.service.AcceptContactRequest(userID, requestorID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Contact request accepted",
	})
}

// RejectContactRequest rejects a contact request
func (h *ContactHandler) RejectContactRequest(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	requestorIDStr := c.Param("id")
	requestorID, err := uuid.Parse(requestorIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid requestor ID",
			},
		})
		return
	}

	if err := h.service.RejectContactRequest(userID, requestorID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Contact request rejected",
	})
}

// GetContacts gets all contacts
func (h *ContactHandler) GetContacts(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	contacts, err := h.service.GetContacts(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve contacts",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    contacts,
	})
}

// GetPendingRequests gets pending contact requests
func (h *ContactHandler) GetPendingRequests(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	requests, err := h.service.GetPendingRequests(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve pending requests",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    requests,
	})
}

// GetSentRequests gets sent contact requests
func (h *ContactHandler) GetSentRequests(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	requests, err := h.service.GetSentRequests(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve sent requests",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    requests,
	})
}

// RemoveContact removes a contact
func (h *ContactHandler) RemoveContact(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	contactIDStr := c.Param("id")
	contactID, err := uuid.Parse(contactIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid contact ID",
			},
		})
		return
	}

	if err := h.service.RemoveContact(userID, contactID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Contact removed",
	})
}

// BlockUser blocks a user
func (h *ContactHandler) BlockUser(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	contactIDStr := c.Param("id")
	contactID, err := uuid.Parse(contactIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid user ID",
			},
		})
		return
	}

	if err := h.service.BlockUser(userID, contactID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "User blocked",
	})
}

// UnblockUser unblocks a user
func (h *ContactHandler) UnblockUser(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	contactIDStr := c.Param("id")
	contactID, err := uuid.Parse(contactIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid user ID",
			},
		})
		return
	}

	if err := h.service.UnblockUser(userID, contactID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "User unblocked",
	})
}

// CheckBlock is an internal endpoint called by chat-service on blocking cache miss.
// No JWT required — it is only reachable on the internal Docker network.
// Query: GET /internal/blocks/check?blocker=<uuid>&blocked=<uuid>
func (h *ContactHandler) CheckBlock(c *gin.Context) {
	blockerID, err := uuid.Parse(c.Query("blocker"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid blocker id"})
		return
	}
	blockedID, err := uuid.Parse(c.Query("blocked"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid blocked id"})
		return
	}

	blocked, err := h.service.IsBlocked(blockerID, blockedID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check block status"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"blocked": blocked})
}

// GetBlockedUsers gets all blocked users
func (h *ContactHandler) GetBlockedUsers(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	blocked, err := h.service.GetBlockedUsers(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve blocked users",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    blocked,
	})
}
