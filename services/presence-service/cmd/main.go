package main

import (
	"context"
	"fmt"
	"os"
	"time"

	mqtt2 "github.com/eclipse/paho.mqtt.golang"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	sharedMiddleware "github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/karan-khatri/chat-app/shared/pkg/health"
	"github.com/karan-khatri/chat-app/shared/pkg/server"
	"github.com/karan-khatri/chat-app/shared/utils"
	"github.com/karan-khatri/chat-app/presence-service/internal/handler"
	"github.com/karan-khatri/chat-app/presence-service/internal/models"
	"github.com/karan-khatri/chat-app/presence-service/internal/repository"
	"github.com/karan-khatri/chat-app/presence-service/internal/service"
	"github.com/karan-khatri/chat-app/presence-service/pkg/mqtt"
	"github.com/karan-khatri/chat-app/presence-service/pkg/websocket"
)

const serviceName = "presence-service"

func main() {
	logger := utils.NewLogger(serviceName)
	logger.Info("Initializing Presence Service...")

	port := getEnv("PORT", "8085")
	redisHost := getEnv("REDIS_HOST", "localhost")
	redisPort := getEnv("REDIS_PORT", "6379")
	redisPassword := getEnv("REDIS_PASSWORD", "")
	mqttBroker := getEnv("MQTT_BROKER", "tcp://localhost:1883")
	mqttClientID := getEnv("MQTT_CLIENT_ID", serviceName)
	mqttUsername := getEnv("MQTT_USERNAME", "")
	mqttPassword := getEnv("MQTT_PASSWORD", "")
	jwtSecret := getEnv("JWT_SECRET", "")

	if jwtSecret == "" || jwtSecret == "your-secret-key" || jwtSecret == "your-super-secret-jwt-key-change-in-production" {
		logger.Fatal("JWT_SECRET must be set to a strong unique secret — refusing to start with an insecure value")
	}

	logger.WithFields(map[string]interface{}{
		"port":        port,
		"redis_host":  redisHost,
		"redis_port":  redisPort,
		"mqtt_broker": mqttBroker,
	}).Info("Configuration loaded")

	redisClient := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", redisHost, redisPort),
		Password: redisPassword,
		DB:       0,
	})

	ctx := context.Background()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		logger.Fatalf("Failed to connect to Redis: %v", err)
	}
	logger.Info("Redis connection established")

	mqttClient := mqtt.NewMQTTClient(mqttBroker, mqttClientID, serviceName, mqttUsername, mqttPassword, logger)
	if err := mqttClient.Connect(); err != nil {
		logger.Fatalf("Failed to connect to MQTT broker: %v", err)
	}
	defer mqttClient.Disconnect()
	logger.Info("MQTT client connected")

	presenceRepo := repository.NewPresenceRepository(redisClient, logger)
	presenceService := service.NewPresenceService(presenceRepo, mqttClient, logger)
	logger.Info("Services initialized")

	hub := websocket.NewHub(logger, redisClient)
	hub.OnDisconnect = func(userID uuid.UUID) {
		if err := presenceService.SetPresence(userID, models.PresenceStatusOffline, ""); err != nil {
			logger.WithError(err).Warnf("Failed to mark user %s offline on disconnect", userID)
		}
		// Broadcast offline status to all remaining connected clients
		hub.Broadcast(map[string]interface{}{
			"type":           "presence_update",
			"user_id":        userID.String(),
			"status":         "offline",
			"custom_message": "",
			"last_seen":      time.Now().UTC().Format(time.RFC3339),
		})
	}
	go hub.Run()
	logger.Info("WebSocket hub started")

	presenceHandler := handler.NewPresenceHandler(presenceService, hub, logger)

	if err := mqttClient.Subscribe("auth/user/deleted", func(client mqtt2.Client, msg mqtt2.Message) {
		logger.Debug("User deleted event received")
	}); err != nil {
		logger.Warnf("Failed to subscribe to auth/user/deleted: %v", err)
	}

	router := gin.New()
	router.Use(sharedMiddleware.RecoveryMiddleware(logger))
	router.Use(sharedMiddleware.RequestIDMiddleware())
	router.Use(sharedMiddleware.LoggerMiddleware(logger))
	router.Use(sharedMiddleware.CORSMiddleware())
	router.Use(sharedMiddleware.SecurityHeadersMiddleware())
	router.Use(sharedMiddleware.MaxBodySizeMiddleware(1 * 1024 * 1024)) // 1 MB

	router.GET("/health/live", health.LiveHandler(serviceName))
	router.GET("/health/ready", health.ReadyHandler(serviceName,
		redisCheck(redisClient),
	))

	v1 := router.Group("/api/v1")
	{
		v1.GET("/presence/:id", presenceHandler.GetPresence)
		v1.POST("/presence/multiple", presenceHandler.GetPresenceMultiple)
		v1.GET("/presence/online/list", presenceHandler.GetOnlineUsers)

		protected := v1.Group("")
		protected.Use(sharedMiddleware.AuthMiddleware(jwtSecret))
		protected.Use(sharedMiddleware.BlacklistCheckMiddleware(redisClient))
		{
			protected.GET("/ws/presence", presenceHandler.HandleWebSocket)
			protected.POST("/presence/status", presenceHandler.SetStatus)
			protected.POST("/presence/heartbeat", presenceHandler.Heartbeat)
		}
	}

	logger.Infof("Presence Service starting on port %s", port)
	if err := server.Run(":"+port, router, logger); err != nil {
		logger.Errorf("Server error: %v", err)
	}
	// Graceful cleanup after HTTP server drains
	hub.Stop()
	logger.Info("WebSocket hub stopped")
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
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}
