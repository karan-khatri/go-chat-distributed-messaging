package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/service"
	"github.com/sirupsen/logrus"
)

type UserHandler struct {
	service service.UserService
	logger  *logrus.Logger
}

func NewUserHandler(service service.UserService, logger *logrus.Logger) *UserHandler {
	return &UserHandler{
		service: service,
		logger:  logger,
	}
}

type CreateProfileRequest struct {
	Username    string `json:"username" binding:"required,min=3,max=30"`
	FirstName   string `json:"first_name" binding:"required,min=2,max=50"`
	LastName    string `json:"last_name" binding:"required,min=2,max=50"`
	Phone       string `json:"phone" binding:"omitempty"`
	DateOfBirth string `json:"date_of_birth" binding:"omitempty"`
	Bio         string `json:"bio" binding:"omitempty,max=500"`
}

type UpdateProfileRequest struct {
	Username    string `json:"username,omitempty" binding:"omitempty,min=3,max=30"`
	FirstName   string `json:"first_name,omitempty" binding:"omitempty,min=2,max=50"`
	LastName    string `json:"last_name,omitempty" binding:"omitempty,min=2,max=50"`
	Phone       string `json:"phone,omitempty"`
	DateOfBirth string `json:"date_of_birth,omitempty"`
	Bio         string `json:"bio,omitempty" binding:"omitempty,max=500"`
	AvatarURL   string `json:"avatar_url,omitempty"`
}

func (h *UserHandler) CreateProfile(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req CreateProfileRequest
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

	var dob *time.Time
	if req.DateOfBirth != "" {
		parsedDOB, err := time.Parse("2006-01-02", req.DateOfBirth)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code":    "BAD_REQUEST",
					"message": "Invalid date_of_birth format, use YYYY-MM-DD",
				},
			})
			return
		}
		dob = &parsedDOB
	}

	profile, err := h.service.CreateProfile(userID, req.Username, req.FirstName, req.LastName, req.Phone, req.Bio, dob)
	if err != nil {
		h.logger.WithFields(logrus.Fields{
			"user_id":  userID,
			"username": req.Username,
			"error":    err.Error(),
		}).Error("Failed to create profile")

		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": err.Error(),
			},
		})
		return
	}

	h.logger.WithFields(logrus.Fields{
		"user_id":  userID,
		"username": req.Username,
	}).Info("Profile created successfully")

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    profile,
	})
}

func (h *UserHandler) GetProfile(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	profile, err := h.service.GetProfile(userID)
	if err != nil {
		h.logger.WithFields(logrus.Fields{
			"user_id": userID,
			"error":   err.Error(),
		}).Warn("Failed to get profile")

		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"code":    "NOT_FOUND",
				"message": err.Error(),
			},
		})
		return
	}

	h.logger.WithFields(logrus.Fields{
		"user_id": userID,
	}).Debug("Profile retrieved successfully")

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    profile,
	})
}

func (h *UserHandler) GetProfileByUsername(c *gin.Context) {
	username := c.Param("username")
	if username == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Username is required",
			},
		})
		return
	}

	profile, err := h.service.GetProfileByUsername(username)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"code":    "NOT_FOUND",
				"message": err.Error(),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    profile,
	})
}

func (h *UserHandler) UpdateProfile(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req UpdateProfileRequest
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

	updates := make(map[string]interface{})
	if req.Username != "" {
		updates["username"] = req.Username
	}
	if req.FirstName != "" {
		updates["first_name"] = req.FirstName
	}
	if req.LastName != "" {
		updates["last_name"] = req.LastName
	}
	if req.Phone != "" {
		updates["phone"] = req.Phone
	}
	if req.DateOfBirth != "" {
		updates["date_of_birth"] = req.DateOfBirth
	}
	if req.Bio != "" {
		updates["bio"] = req.Bio
	}
	if req.AvatarURL != "" {
		if !strings.HasPrefix(req.AvatarURL, "/uploads/avatars/") {
			c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "avatar_url must reference an internal upload path",
			}})
			return
		}
		updates["avatar_url"] = req.AvatarURL
	}

	profile, err := h.service.UpdateProfile(userID, updates)
	if err != nil {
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
		"data":    profile,
	})
}

// GetProfileByUserID resolves a participant UUID to a display profile.
func (h *UserHandler) GetProfileByUserID(c *gin.Context) {
	userIDStr := c.Param("user_id")
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid user ID"},
		})
		return
	}

	profile, err := h.service.GetProfile(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{"code": "NOT_FOUND", "message": "Profile not found"},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": profile})
}

// parseUserID extracts and parses the authenticated user's UUID from the Gin context.
// It writes an error response and returns false if the claim is missing or malformed.
func parseUserID(c *gin.Context) (uuid.UUID, bool) {
	raw, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "User not authenticated"}})
		return uuid.UUID{}, false
	}
	str, ok := raw.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Malformed authentication context"}})
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(str)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "Invalid user ID in token"}})
		return uuid.UUID{}, false
	}
	return id, true
}

func (h *UserHandler) SearchProfiles(c *gin.Context) {
	q := c.Query("q")
	if len(strings.TrimSpace(q)) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Search query must be at least 2 characters",
			},
		})
		return
	}

	limit := 10
	if c.Query("limit") != "" {
		fmt.Sscanf(c.Query("limit"), "%d", &limit)
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	profiles, err := h.service.SearchProfiles(q, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to search profiles",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    profiles,
	})
}
