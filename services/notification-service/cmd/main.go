package main

import (
	"context"
	"fmt"
	"os"

	"github.com/gin-gonic/gin"
	notifHandler "github.com/karan-khatri/chat-app/notification-service/internal/handler"
	"github.com/karan-khatri/chat-app/notification-service/internal/repository"
	"github.com/karan-khatri/chat-app/notification-service/internal/service"
	notifMQTT "github.com/karan-khatri/chat-app/notification-service/pkg/mqtt"
	"github.com/karan-khatri/chat-app/notification-service/pkg/database"
	sharedMiddleware "github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/karan-khatri/chat-app/shared/pkg/health"
	"github.com/karan-khatri/chat-app/shared/pkg/server"
	"github.com/karan-khatri/chat-app/shared/utils"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const serviceName = "notification-service"

func main() {
	logger := utils.NewLogger(serviceName)
	logger.Info("Initializing Notification Service...")

	port := getEnv("PORT", "8084")
	jwtSecret := getEnv("JWT_SECRET", "")
	if jwtSecret == "" || jwtSecret == "your-secret-key" || jwtSecret == "your-super-secret-jwt-key-change-in-production" {
		logger.Fatal("JWT_SECRET must be set to a strong unique secret — refusing to start with an insecure value")
	}

	db := initDB(logger)
	redisClient := initRedis(logger)

	mqttClient := initMQTT(logger)
	defer mqttClient.Disconnect()

	notifRepo := repository.NewNotificationRepository(db)
	notifService := service.NewNotificationService(notifRepo, logger)
	mqttHandlerInst := notifHandler.NewMQTTHandler(notifService, logger)
	notifHandlerInst := notifHandler.NewNotificationHandler(notifRepo, logger)

	subscribeEvents(mqttClient, mqttHandlerInst, logger)

	router := buildRouter(notifHandlerInst, jwtSecret, db, redisClient, logger)
	logger.Infof("Notification Service starting on port %s", port)
	if err := server.Run(":"+port, router, logger); err != nil {
		logger.Errorf("Server error: %v", err)
	}
}

func initDB(logger *logrus.Logger) *gorm.DB {
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable",
		getEnv("DB_HOST", "localhost"),
		getEnv("DB_USER", "postgres"),
		getEnv("DB_PASSWORD", "postgres"),
		getEnv("DB_NAME", "notification_db"),
		getEnv("DB_PORT", "5432"),
	)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		logger.Fatalf("Failed to connect to database: %v", err)
	}
	if err := database.Migrate(db); err != nil {
		logger.Fatalf("Failed to migrate database: %v", err)
	}
	if err := database.ConfigurePool(db); err != nil {
		logger.Fatalf("Failed to configure DB pool: %v", err)
	}
	logger.Info("Database ready")
	return db
}

func initRedis(logger *logrus.Logger) *redis.Client {
	client := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", getEnv("REDIS_HOST", "localhost"), getEnv("REDIS_PORT", "6379")),
		Password: getEnv("REDIS_PASSWORD", ""),
		DB:       1, // DB 1 separated from blocking-cache (DB 0)
	})
	if err := client.Ping(context.Background()).Err(); err != nil {
		logger.Warnf("Redis unavailable (%v) — token blacklist disabled", err)
		return nil
	}
	logger.Info("Redis connected")
	return client
}

func initMQTT(logger *logrus.Logger) *notifMQTT.MQTTClient {
	client := notifMQTT.NewMQTTClient(
		getEnv("MQTT_BROKER", "tcp://localhost:1883"),
		getEnv("MQTT_CLIENT_ID", serviceName),
		serviceName,
		getEnv("MQTT_USERNAME", ""),
		getEnv("MQTT_PASSWORD", ""),
		logger,
	)
	if err := client.Connect(); err != nil {
		logger.Fatalf("Failed to connect to MQTT broker: %v", err)
	}
	logger.Info("MQTT client connected")
	return client
}

func subscribeEvents(client *notifMQTT.MQTTClient, h *notifHandler.MQTTHandler, logger *logrus.Logger) {
	subs := map[string]notifMQTT.MessageHandler{
		"chat/message/sent":      h.HandleMessageSent(),
		"user/contact/requested": h.HandleContactRequested(),
		"user/contact/accepted":  h.HandleContactAccepted(),
	}
	for topic, fn := range subs {
		if err := client.Subscribe(topic, fn); err != nil {
			logger.WithError(err).Warnf("Failed to subscribe to %s", topic)
		} else {
			logger.Infof("Subscribed to %s", topic)
		}
	}
}

func buildRouter(h *notifHandler.NotificationHandler, jwtSecret string, db *gorm.DB, redisClient *redis.Client, logger *logrus.Logger) *gin.Engine {
	r := gin.New()
	r.Use(sharedMiddleware.RecoveryMiddleware(logger))
	r.Use(sharedMiddleware.RequestIDMiddleware())
	r.Use(sharedMiddleware.LoggerMiddleware(logger))
	r.Use(sharedMiddleware.CORSMiddleware())
	r.Use(sharedMiddleware.SecurityHeadersMiddleware())
	r.Use(sharedMiddleware.MaxBodySizeMiddleware(1 * 1024 * 1024)) // 1 MB

	r.GET("/health/live", health.LiveHandler(serviceName))
	r.GET("/health/ready", health.ReadyHandler(serviceName,
		postgresCheck(db),
		redisCheck(redisClient),
	))

	v1 := r.Group("/api/v1/notifications")
	v1.Use(sharedMiddleware.AuthMiddleware(jwtSecret))
	v1.Use(sharedMiddleware.BlacklistCheckMiddleware(redisClient))
	{
		v1.GET("", h.List)
		v1.POST("/:id/read", h.MarkRead)
		v1.GET("/preferences", h.GetPreferences)
		v1.PUT("/preferences", h.UpdatePreferences)
		v1.DELETE("/:id", h.Delete)
	}
	return r
}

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

func getEnv(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
