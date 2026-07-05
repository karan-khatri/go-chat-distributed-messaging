package handler

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/user-service/internal/service"
	"github.com/sirupsen/logrus"
)

type SettingsHandler struct {
	service service.SettingsService
	logger  *logrus.Logger
}

func NewSettingsHandler(service service.SettingsService, logger *logrus.Logger) *SettingsHandler {
	return &SettingsHandler{
		service: service,
		logger:  logger,
	}
}

func (h *SettingsHandler) GetSettings(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	settings, err := h.service.GetSettings(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve settings",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    settings,
	})
}

var allowedSettingsFields = map[string]bool{
	"notifications_enabled":  true,
	"email_notifications":    true,
	"push_notifications":     true,
	"message_sound_enabled":  true,
	"show_read_receipts":     true,
	"show_typing_indicator":  true,
	"show_online_status":     true,
	"show_last_seen":         true,
	"theme":                  true,
	"language":               true,
	"timezone":               true,
	"message_preview_enabled": true,
	"group_invites_enabled":  true,
}

var allowedPrivacyFields = map[string]bool{
	"profile_visibility":       true,
	"last_seen_visibility":     true,
	"online_status_visibility": true,
	"who_can_message_me":       true,
	"who_can_add_to_groups":    true,
	"read_receipts_enabled":    true,
	"blocked_users_only":       true,
}

func filterUpdates(raw map[string]interface{}, allowed map[string]bool) map[string]interface{} {
	out := make(map[string]interface{}, len(raw))
	for k, v := range raw {
		if allowed[k] {
			out[k] = v
		}
	}
	return out
}

func (h *SettingsHandler) UpdateSettings(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var raw map[string]interface{}
	if err := c.ShouldBindJSON(&raw); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid request body",
			},
		})
		return
	}

	updates := filterUpdates(raw, allowedSettingsFields)
	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "No valid fields provided",
			},
		})
		return
	}

	settings, err := h.service.UpdateSettings(userID, updates)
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
		"data":    settings,
	})
}

func (h *SettingsHandler) GetPrivacySettings(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	settings, err := h.service.GetPrivacySettings(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to retrieve privacy settings",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    settings,
	})
}

func (h *SettingsHandler) UpdatePrivacySettings(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var raw map[string]interface{}
	if err := c.ShouldBindJSON(&raw); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Invalid request body",
			},
		})
		return
	}

	updates := filterUpdates(raw, allowedPrivacyFields)
	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "No valid fields provided",
			},
		})
		return
	}

	settings, err := h.service.UpdatePrivacySettings(userID, updates)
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
		"data":    settings,
	})
}

type AvatarHandler struct {
	userService service.UserService
	logger      *logrus.Logger
	uploadDir   string
}

func NewAvatarHandler(userService service.UserService, logger *logrus.Logger, uploadDir string) *AvatarHandler {
	return &AvatarHandler{
		userService: userService,
		logger:      logger,
		uploadDir:   uploadDir,
	}
}

func (h *AvatarHandler) UploadAvatar(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	file, err := c.FormFile("avatar")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Avatar file is required",
			},
		})
		return
	}

	if file.Size > 5*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "File size must be less than 5MB",
			},
		})
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".gif" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "Only JPG, PNG, and GIF files are allowed",
			},
		})
		return
	}

	// Validate file type by magic bytes — extension alone is attacker-controlled
	// and cannot be trusted to identify the actual file format.
	src, err := file.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to process upload"},
		})
		return
	}
	header := make([]byte, 512)
	n, _ := src.Read(header)
	src.Close()
	detectedType := http.DetectContentType(header[:n])
	if detectedType != "image/jpeg" && detectedType != "image/png" &&
		detectedType != "image/gif" && detectedType != "image/webp" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"code":    "BAD_REQUEST",
				"message": "File content does not match an allowed image type",
			},
		})
		return
	}

	if err := os.MkdirAll(h.uploadDir, 0755); err != nil {
		h.logger.WithError(err).Error("Failed to create upload directory")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to upload avatar",
			},
		})
		return
	}

	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	filePath := filepath.Join(h.uploadDir, filename)

	if err := c.SaveUploadedFile(file, filePath); err != nil {
		h.logger.WithError(err).Error("Failed to save avatar file")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to save avatar",
			},
		})
		return
	}

	avatarURL := fmt.Sprintf("/uploads/avatars/%s", filename)
	updates := map[string]interface{}{
		"avatar_url": avatarURL,
	}

	profile, err := h.userService.UpdateProfile(userID, updates)
	if err != nil {
		// Delete the uploaded file if profile update fails
		os.Remove(filePath)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to update profile",
			},
		})
		return
	}

	h.logger.WithFields(logrus.Fields{
		"user_id":    userID,
		"avatar_url": avatarURL,
	}).Info("Avatar uploaded successfully")

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"avatar_url": avatarURL,
			"profile":    profile,
		},
	})
}

func (h *AvatarHandler) DeleteAvatar(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	profile, err := h.userService.GetProfile(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"code":    "NOT_FOUND",
				"message": "Profile not found",
			},
		})
		return
	}

	if profile.AvatarURL != "" {
		filename := filepath.Base(profile.AvatarURL)
		filePath := filepath.Join(h.uploadDir, filename)
		os.Remove(filePath) // Ignore error if file doesn't exist
	}

	updates := map[string]interface{}{
		"avatar_url": "",
	}

	if _, err := h.userService.UpdateProfile(userID, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to update profile",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Avatar deleted",
	})
}

func (h *AvatarHandler) ServeAvatar(c *gin.Context) {
	// Strip all directory components from the URL parameter to prevent path traversal.
	// filepath.Base("../../etc/passwd") → "passwd"; a bare ".." → ".".
	filename := filepath.Base(c.Param("filename"))
	if filename == "." || filename == string(filepath.Separator) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid filename"},
		})
		return
	}

	absDir, err := filepath.Abs(h.uploadDir)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{"code": "INTERNAL_SERVER_ERROR", "message": "Failed to read avatar"},
		})
		return
	}
	filePath := filepath.Join(absDir, filename)

	// Defense-in-depth: confirm the resolved path is still inside the upload directory.
	if !strings.HasPrefix(filePath, absDir+string(filepath.Separator)) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "BAD_REQUEST", "message": "Invalid filename"},
		})
		return
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"code":    "NOT_FOUND",
				"message": "Avatar not found",
			},
		})
		return
	}

	file, err := os.Open(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"code":    "INTERNAL_SERVER_ERROR",
				"message": "Failed to read avatar",
			},
		})
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(filename))
	contentType := "image/jpeg"
	switch ext {
	case ".png":
		contentType = "image/png"
	case ".gif":
		contentType = "image/gif"
	}

	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "public, max-age=31536000")

	io.Copy(c.Writer, file)
}
