package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	sharedMiddleware "github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/karan-khatri/chat-app/shared/pkg/health"
	"github.com/karan-khatri/chat-app/shared/pkg/server"
	"github.com/karan-khatri/chat-app/shared/utils"
	"github.com/karan-khatri/chat-app/user-service/internal/handler"
	"github.com/karan-khatri/chat-app/user-service/internal/repository"
	"github.com/karan-khatri/chat-app/user-service/internal/service"
	"github.com/karan-khatri/chat-app/user-service/pkg/database"
	"github.com/karan-khatri/chat-app/user-service/pkg/mqtt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const serviceName = "user-service"

func main() {
	logger := utils.NewLogger(serviceName)
	logger.Info("Initializing User Service...")

	port := getEnv("PORT", "8082")
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbPassword := getEnv("DB_PASSWORD", "postgres")
	dbName := getEnv("DB_NAME", "user_db")
	jwtSecret := getEnv("JWT_SECRET", "")
	mqttBroker := getEnv("MQTT_BROKER", "tcp://localhost:1883")
	mqttClientID := getEnv("MQTT_CLIENT_ID", serviceName)
	mqttUsername := getEnv("MQTT_USERNAME", "")
	mqttPassword := getEnv("MQTT_PASSWORD", "")
	internalSecret := getEnv("INTERNAL_SECRET", "")
	redisHost := getEnv("REDIS_HOST", "localhost")
	redisPort := getEnv("REDIS_PORT", "6379")
	redisPassword := getEnv("REDIS_PASSWORD", "")

	if jwtSecret == "" || jwtSecret == "your-secret-key" || jwtSecret == "your-super-secret-jwt-key-change-in-production" {
		logger.Fatal("JWT_SECRET must be set to a strong unique secret — refusing to start with an insecure value")
	}
	if internalSecret == "" {
		env := os.Getenv("APP_ENV")
		if env == "development" || env == "dev" {
			logger.Warn("INTERNAL_SECRET is not set — /internal endpoints accessible without authentication (dev only)")
		} else {
			logger.Fatal("INTERNAL_SECRET must be set (set APP_ENV=development to bypass this check in local dev)")
		}
	}

	logger.WithFields(map[string]interface{}{
		"port":        port,
		"db_host":     dbHost,
		"db_port":     dbPort,
		"db_name":     dbName,
		"mqtt_broker": mqttBroker,
		"redis_host":  redisHost,
		"redis_port":  redisPort,
	}).Info("Configuration loaded")

	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable",
		dbHost, dbUser, dbPassword, dbName, dbPort)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		logger.Fatalf("Failed to connect to database: %v", err)
	}
	logger.Info("Database connection established")

	if err := database.Migrate(db); err != nil {
		logger.Fatalf("Failed to migrate database: %v", err)
	}
	if err := database.ConfigurePool(db); err != nil {
		logger.Fatalf("Failed to configure DB pool: %v", err)
	}
	logger.Info("Database migrations and pool configured")

	redisClient := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", redisHost, redisPort),
		Password: redisPassword,
		DB:       0,
	})

	ctx := context.Background()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		logger.Warnf("Failed to connect to Redis: %v (continuing without cache)", err)
		redisClient = nil
	} else {
		logger.Info("Redis connection established")
	}

	mqttClient := mqtt.NewMQTTClient(mqttBroker, mqttClientID, serviceName, mqttUsername, mqttPassword, logger)
	if err := mqttClient.Connect(); err != nil {
		logger.Fatalf("Failed to connect to MQTT broker: %v", err)
	}
	defer mqttClient.Disconnect()
	logger.Info("MQTT client connected")

	userRepo := repository.NewUserRepository(db)
	contactRepo := repository.NewContactRepository(db)
	settingsRepo := repository.NewSettingsRepository(db)
	logger.Info("Repositories initialized")

	userService := service.NewUserService(userRepo)
	contactService := service.NewContactService(contactRepo, userRepo, mqttClient, redisClient, db, logger)
	settingsService := service.NewSettingsService(settingsRepo)
	logger.Info("Services initialized")

	userHandler := handler.NewUserHandler(userService, logger)
	contactHandler := handler.NewContactHandler(contactService, logger)
	settingsHandler := handler.NewSettingsHandler(settingsService, logger)
	avatarHandler := handler.NewAvatarHandler(userService, logger, "./uploads/avatars")
	mqttHandler := handler.NewMQTTHandler(userRepo, settingsRepo, logger)
	logger.Info("Handlers initialized")

	if err := mqttClient.Subscribe("auth/user/registered", mqttHandler.HandleUserRegistered()); err != nil {
		logger.Errorf("Failed to subscribe to auth/user/registered: %v", err)
	} else {
		logger.Info("Subscribed to auth/user/registered events")
	}

	if err := mqttClient.Subscribe("auth/user/deleted", mqttHandler.HandleUserDeleted()); err != nil {
		logger.Errorf("Failed to subscribe to auth/user/deleted: %v", err)
	} else {
		logger.Info("Subscribed to auth/user/deleted events")
	}

	router := gin.New()
	router.Use(sharedMiddleware.RecoveryMiddleware(logger))
	router.Use(sharedMiddleware.RequestIDMiddleware())
	router.Use(sharedMiddleware.LoggerMiddleware(logger))
	router.Use(sharedMiddleware.CORSMiddleware())
	router.Use(sharedMiddleware.SecurityHeadersMiddleware())
	router.Use(sharedMiddleware.MaxBodySizeMiddleware(5 * 1024 * 1024)) // 5 MB

	router.GET("/health/live", health.LiveHandler(serviceName))
	router.GET("/health/ready", health.ReadyHandler(serviceName,
		postgresCheck(db),
		redisCheck(redisClient),
	))

	// Internal routes — only reachable from within the Docker network.
	// Require the X-Internal-Secret header so an accidentally-exposed service
	// cannot be queried without the shared secret.
	internal := router.Group("/internal")
	internal.Use(internalSecretMiddleware(internalSecret))
	{
		internal.GET("/blocks/check", contactHandler.CheckBlock)
	}

	v1 := router.Group("/api/v1")
	{
		v1.GET("/users/:username", userHandler.GetProfileByUsername)
		v1.GET("/users/search", userHandler.SearchProfiles)
		v1.GET("/users/by-id/:user_id", userHandler.GetProfileByUserID)
		v1.GET("/uploads/avatars/:filename", avatarHandler.ServeAvatar)

		const pathProfile = "/profile"

		protected := v1.Group("")
		protected.Use(sharedMiddleware.AuthMiddleware(jwtSecret))
		protected.Use(sharedMiddleware.BlacklistCheckMiddleware(redisClient))
		{
			protected.POST(pathProfile, userHandler.CreateProfile)
			protected.GET(pathProfile, userHandler.GetProfile)
			protected.PUT(pathProfile, userHandler.UpdateProfile)

			protected.POST(pathProfile+"/avatar", avatarHandler.UploadAvatar)
			protected.DELETE(pathProfile+"/avatar", avatarHandler.DeleteAvatar)

			protected.POST("/contacts", contactHandler.SendContactRequest)
			protected.GET("/contacts", contactHandler.GetContacts)
			protected.GET("/contacts/pending", contactHandler.GetPendingRequests)
			protected.GET("/contacts/sent", contactHandler.GetSentRequests)
			protected.GET("/contacts/blocked", contactHandler.GetBlockedUsers)
			protected.POST("/contacts/:id/accept", contactHandler.AcceptContactRequest)
			protected.POST("/contacts/:id/reject", contactHandler.RejectContactRequest)
			protected.DELETE("/contacts/:id", contactHandler.RemoveContact)
			protected.POST("/contacts/:id/block", contactHandler.BlockUser)
			protected.POST("/contacts/:id/unblock", contactHandler.UnblockUser)

			protected.GET("/settings", settingsHandler.GetSettings)
			protected.PUT("/settings", settingsHandler.UpdateSettings)
			protected.GET("/settings/privacy", settingsHandler.GetPrivacySettings)
			protected.PUT("/settings/privacy", settingsHandler.UpdatePrivacySettings)
		}
	}

	logger.Infof("User Service starting on port %s", port)
	if err := server.Run(":"+port, router, logger); err != nil {
		logger.Errorf("Server error: %v", err)
	}
}

func getEnv(key, defaultValue string) string {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}

// internalSecretMiddleware rejects requests that don't carry the shared
// X-Internal-Secret header. When secret is empty the middleware is a no-op
// so local development without INTERNAL_SECRET still works.
func postgresCheck(db *gorm.DB) health.Check {
	return health.Check{Name: "postgres", Ping: func() error {
		sqlDB, err := db.DB()
		if err != nil {
			return err
		}
		return sqlDB.Ping()
	}}
}

func redisCheck(client *redis.Client) health.Check {
	return health.Check{Name: "redis", Ping: func() error {
		if client == nil {
			return nil
		}
		return client.Ping(context.Background()).Err()
	}}
}

func internalSecretMiddleware(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if secret != "" && c.GetHeader("X-Internal-Secret") != secret {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			c.Abort()
			return
		}
		c.Next()
	}
}
