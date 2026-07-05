package router

import (
	"github.com/gin-gonic/gin"
	"github.com/karan-khatri/chat-app/api-gateway/internal/handler"
	"github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/redis/go-redis/v9"
)

// SetupRoutes configures all routes for the API Gateway.
// Each route path matches exactly what the downstream service expects
// so the gateway can forward the full path without rewriting.
func SetupRoutes(r *gin.Engine, urls handler.ServiceURLs, jwtSecret string, redisClient *redis.Client) {
	r.GET("/health/live", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "service": "api-gateway"})
	})
	r.GET("/health/ready", handler.HealthHandler(urls))
	r.GET("/health", handler.HealthHandler(urls)) // kept for backwards compat

	proxy := handler.NewProxyHandler(urls)
	auth := middleware.AuthMiddleware(jwtSecret)
	blacklist := middleware.BlacklistCheckMiddleware(redisClient)
	// Per-user rate limit: 300 requests per minute for authenticated users
	userRateLimit := middleware.UserRateLimitMiddleware(redisClient, 300)

	// Tight rate limit for sensitive auth endpoints: 0.2 req/s (1 per 5 s), burst 5
	authRateLimit := middleware.RateLimitMiddleware(0.2, 5)
	// Moderate rate limit for unauthenticated public lookup endpoints
	publicLookupRateLimit := middleware.RateLimitMiddleware(5, 20)

	const (
		pathProfile  = "/profile"
		pathContacts = "/contacts"
		pathSettings = "/settings"
	)

	v1 := r.Group("/api/v1")

	authGroup := v1.Group("")
	{
		authGroup.POST("/register", authRateLimit, proxy.ProxyToAuth)
		authGroup.POST("/login", authRateLimit, proxy.ProxyToAuth)
		authGroup.POST("/refresh", proxy.ProxyToAuth)
		authGroup.POST("/logout", proxy.ProxyToAuth)
		authGroup.POST("/verify", proxy.ProxyToAuth)
		authGroup.POST("/resend-verification", authRateLimit, proxy.ProxyToAuth)
		authGroup.POST("/forgot-password", authRateLimit, proxy.ProxyToAuth)
		authGroup.POST("/reset-password", authRateLimit, proxy.ProxyToAuth)
		authGroup.GET("/validate", proxy.ProxyToAuth)
		authGroup.GET("/me", auth, blacklist, userRateLimit, proxy.ProxyToAuth)
	}

	// ── User routes ───────────────────────────────────────────────────────
	v1.GET("/users/:username", publicLookupRateLimit, proxy.ProxyToUser)
	v1.GET("/users/search", publicLookupRateLimit, proxy.ProxyToUser)
	v1.GET("/users/by-id/:user_id", publicLookupRateLimit, proxy.ProxyToUser)
	v1.GET("/uploads/avatars/:filename", proxy.ProxyToUser)

	userProtected := v1.Group("")
	userProtected.Use(auth, blacklist, userRateLimit)
	{
		userProtected.POST(pathProfile, proxy.ProxyToUser)
		userProtected.GET(pathProfile, proxy.ProxyToUser)
		userProtected.PUT(pathProfile, proxy.ProxyToUser)

		userProtected.POST(pathProfile+"/avatar", proxy.ProxyToUser)
		userProtected.DELETE(pathProfile+"/avatar", proxy.ProxyToUser)

		userProtected.POST(pathContacts, proxy.ProxyToUser)
		userProtected.GET(pathContacts, proxy.ProxyToUser)
		userProtected.GET(pathContacts+"/pending", proxy.ProxyToUser)
		userProtected.GET(pathContacts+"/sent", proxy.ProxyToUser)
		userProtected.GET(pathContacts+"/blocked", proxy.ProxyToUser)
		userProtected.POST(pathContacts+"/:id/accept", proxy.ProxyToUser)
		userProtected.POST(pathContacts+"/:id/reject", proxy.ProxyToUser)
		userProtected.DELETE(pathContacts+"/:id", proxy.ProxyToUser)
		userProtected.POST(pathContacts+"/:id/block", proxy.ProxyToUser)
		userProtected.POST(pathContacts+"/:id/unblock", proxy.ProxyToUser)

		userProtected.GET(pathSettings, proxy.ProxyToUser)
		userProtected.PUT(pathSettings, proxy.ProxyToUser)
		userProtected.GET(pathSettings+"/privacy", proxy.ProxyToUser)
		userProtected.PUT(pathSettings+"/privacy", proxy.ProxyToUser)
	}

	// ── Chat routes ───────────────────────────────────────────────────────
	chatProtected := v1.Group("")
	chatProtected.Use(auth, blacklist, userRateLimit)
	{
		chatProtected.POST("/conversations", proxy.ProxyToChat)
		chatProtected.GET("/conversations", proxy.ProxyToChat)
		chatProtected.GET("/conversations/:id", proxy.ProxyToChat)
		chatProtected.GET("/conversations/:id/messages", proxy.ProxyToChat)
		chatProtected.POST("/conversations/:id/messages", proxy.ProxyToChat)
		chatProtected.PUT("/conversations/:id/messages/:msg_id", proxy.ProxyToChat)
		chatProtected.PUT("/conversations/:id/read", proxy.ProxyToChat)
		chatProtected.DELETE("/conversations/:id/messages/:msg_id", proxy.ProxyToChat)
		chatProtected.PUT("/conversations/:id/participants/:user_id/role", proxy.ProxyToChat)
	}

	// ── Notification routes ───────────────────────────────────────────────
	notifProtected := v1.Group("/notifications")
	notifProtected.Use(auth, blacklist, userRateLimit)
	{
		notifProtected.GET("", proxy.ProxyToNotification)
		notifProtected.POST("/:id/read", proxy.ProxyToNotification)
		notifProtected.GET("/preferences", proxy.ProxyToNotification)
		notifProtected.PUT("/preferences", proxy.ProxyToNotification)
		notifProtected.DELETE("/:id", proxy.ProxyToNotification)
	}

	// ── Presence routes ───────────────────────────────────────────────────
	presenceProtected := v1.Group("/presence")
	presenceProtected.Use(auth, blacklist, userRateLimit)
	{
		presenceProtected.GET("/:id", proxy.ProxyToPresence)
		presenceProtected.POST("/multiple", proxy.ProxyToPresence)
		presenceProtected.GET("/online/list", proxy.ProxyToPresence)
		presenceProtected.POST("/status", proxy.ProxyToPresence)
		presenceProtected.POST("/heartbeat", proxy.ProxyToPresence)
	}

	// ── WebSocket tunnels ─────────────────────────────────────────────────
	v1.GET("/ws", auth, blacklist, userRateLimit, proxy.ProxyToChatWS)
	v1.GET("/ws/presence", auth, blacklist, userRateLimit, proxy.ProxyToPresenceWS)
}
