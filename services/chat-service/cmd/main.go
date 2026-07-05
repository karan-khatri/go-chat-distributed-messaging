package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	mqtt2 "github.com/eclipse/paho.mqtt.golang"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/karan-khatri/chat-app/chat-service/internal/handler"
	"github.com/karan-khatri/chat-app/chat-service/internal/repository"
	"github.com/karan-khatri/chat-app/chat-service/internal/service"
	"github.com/karan-khatri/chat-app/chat-service/pkg/cache"
	"github.com/karan-khatri/chat-app/chat-service/pkg/database"
	"github.com/karan-khatri/chat-app/chat-service/pkg/mqtt"
	"github.com/karan-khatri/chat-app/chat-service/pkg/websocket"
	sharedMiddleware "github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/karan-khatri/chat-app/shared/pkg/health"
	"github.com/karan-khatri/chat-app/shared/pkg/server"
	"github.com/karan-khatri/chat-app/shared/utils"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const serviceName = "chat-service"

func main() {
	logger := utils.NewLogger(serviceName)
	logger.Info("Initializing Chat Service...")

	port := getEnv("PORT", "8083")
	jwtSecret := getEnv("JWT_SECRET", "")
	userServiceURL := getEnv("USER_SERVICE_URL", "http://localhost:8082")
	internalSecret := getEnv("INTERNAL_SECRET", "")

	if jwtSecret == "" || jwtSecret == "your-secret-key" || jwtSecret == "your-super-secret-jwt-key-change-in-production" {
		logger.Fatal("JWT_SECRET must be set to a strong unique secret — refusing to start with an insecure value")
	}

	db := initDB(logger)
	redisClient := initRedis(logger)
	blockingCache := initBlockingCache(redisClient, logger)
	mqttClient := initMQTT(logger)
	defer mqttClient.Disconnect()

	subscribeBlockingEvents(mqttClient, blockingCache, logger)

	chatRepo := repository.NewChatRepository(db)
	chatService := service.NewChatService(chatRepo, mqttClient, blockingCache, userServiceURL, internalSecret, db, logger)

	hub := websocket.NewHub(redisClient, func(conversationID uuid.UUID) ([]uuid.UUID, error) {
		participants, err := chatRepo.GetParticipants(conversationID)
		if err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, 0, len(participants))
		for _, p := range participants {
			ids = append(ids, p.UserID)
		}
		return ids, nil
	}, logger)
	go hub.Run()
	logger.Info("WebSocket hub started")
	chatHandler := handler.NewChatHandler(chatService, hub, logger)
	logger.Info("Dependencies initialized")

	router := buildRouter(chatHandler, jwtSecret, db, redisClient, logger)

	logger.Infof("Chat Service starting on port %s", port)
	if err := server.Run(":"+port, router, logger); err != nil {
		logger.Errorf("Server error: %v", err)
	}
	// Graceful cleanup after HTTP server drains
	hub.Stop()
	logger.Info("WebSocket hub stopped")
}

func initDB(logger *logrus.Logger) *gorm.DB {
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable",
		getEnv("DB_HOST", "localhost"),
		getEnv("DB_USER", "postgres"),
		getEnv("DB_PASSWORD", "postgres"),
		getEnv("DB_NAME", "chat_db"),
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
		DB:       0,
	})
	if err := client.Ping(context.Background()).Err(); err != nil {
		logger.Warnf("Redis unavailable (%v) — WebSocket hub will run in single-instance mode", err)
		return nil
	}
	logger.Info("Redis connected")
	return client
}

func initBlockingCache(redisClient *redis.Client, logger *logrus.Logger) *cache.BlockingCache {
	if redisClient == nil {
		return nil
	}
	ttlHours, _ := strconv.Atoi(getEnv("BLOCK_CACHE_TTL_HOURS", "1"))
	if ttlHours <= 0 {
		ttlHours = 1
	}
	logger.Infof("Blocking cache initialized (TTL %dh)", ttlHours)
	return cache.NewBlockingCache(redisClient, logger, time.Duration(ttlHours)*time.Hour)
}

func initMQTT(logger *logrus.Logger) *mqtt.MQTTClient {
	client := mqtt.NewMQTTClient(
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

func subscribeBlockingEvents(mqttClient *mqtt.MQTTClient, bc *cache.BlockingCache, logger *logrus.Logger) {
	if bc == nil {
		return
	}
	sub := func(topic string, fn func([]byte) error) {
		err := mqttClient.Subscribe(topic, func(_ mqtt2.Client, msg mqtt2.Message) {
			if err := fn(msg.Payload()); err != nil {
				logger.WithError(err).Errorf("Failed to handle %s event", topic)
			}
		})
		if err != nil {
			logger.WithError(err).Warnf("Failed to subscribe to %s", topic)
		}
	}
	sub("user/contact/blocked", bc.HandleBlockEvent)
	sub("user/contact/unblocked", bc.HandleUnblockEvent)
	logger.Info("Subscribed to blocking events")
}

func buildRouter(chatHandler *handler.ChatHandler, jwtSecret string, db *gorm.DB, redisClient *redis.Client, logger *logrus.Logger) *gin.Engine {
	r := gin.New()
	r.Use(sharedMiddleware.RecoveryMiddleware(logger))
	r.Use(sharedMiddleware.RequestIDMiddleware())
	r.Use(sharedMiddleware.LoggerMiddleware(logger))
	r.Use(sharedMiddleware.CORSMiddleware())
	r.Use(sharedMiddleware.SecurityHeadersMiddleware())
	r.Use(sharedMiddleware.MaxBodySizeMiddleware(5 * 1024 * 1024)) // 5 MB

	r.GET("/health/live", health.LiveHandler(serviceName))
	r.GET("/health/ready", health.ReadyHandler(serviceName,
		postgresCheck(db),
		redisCheck(redisClient),
	))

	v1 := r.Group("/api/v1")
	v1.Use(sharedMiddleware.AuthMiddleware(jwtSecret))
	v1.Use(sharedMiddleware.BlacklistCheckMiddleware(redisClient))
	{
		v1.GET("/ws", chatHandler.HandleWebSocket)
		v1.POST("/conversations", chatHandler.CreateConversation)
		v1.GET("/conversations", chatHandler.GetConversations)
		v1.GET("/conversations/:id", chatHandler.GetConversation)
		v1.GET("/conversations/:id/messages", chatHandler.GetMessages)
		v1.POST("/conversations/:id/messages", chatHandler.SendMessage)
		v1.PUT("/conversations/:id/messages/:msg_id", chatHandler.EditMessage)
		v1.PUT("/conversations/:id/read", chatHandler.MarkAsRead)
		v1.DELETE("/conversations/:id/messages/:msg_id", chatHandler.DeleteMessage)
		v1.PUT("/conversations/:id/participants/:user_id/role", chatHandler.UpdateParticipantRole)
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
