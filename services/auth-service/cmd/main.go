package main

import (
	"context"
	"fmt"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/karan-khatri/chat-app/auth-service/internal/handler"
	"github.com/karan-khatri/chat-app/auth-service/internal/repository"
	"github.com/karan-khatri/chat-app/auth-service/internal/service"
	"github.com/karan-khatri/chat-app/auth-service/pkg/database"
	"github.com/karan-khatri/chat-app/auth-service/pkg/email"
	"github.com/karan-khatri/chat-app/auth-service/pkg/mqtt"
	sharedMiddleware "github.com/karan-khatri/chat-app/shared/middleware"
	"github.com/karan-khatri/chat-app/shared/pkg/health"
	"github.com/karan-khatri/chat-app/shared/pkg/server"
	"github.com/karan-khatri/chat-app/shared/utils"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const serviceName = "auth-service"

func main() {
	logger := utils.NewLogger(serviceName)
	logger.Info("Initializing Auth Service...")

	port := getEnv("PORT", "8081")
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbPassword := getEnv("DB_PASSWORD", "postgres")
	dbName := getEnv("DB_NAME", "auth_db")
	jwtSecret := getEnv("JWT_SECRET", "")
	mqttBroker := getEnv("MQTT_BROKER", "tcp://localhost:1883")
	mqttClientID := getEnv("MQTT_CLIENT_ID", serviceName)
	mqttUsername := getEnv("MQTT_USERNAME", "")
	mqttPassword := getEnv("MQTT_PASSWORD", "")

	if jwtSecret == "" || jwtSecret == "your-secret-key" || jwtSecret == "your-super-secret-jwt-key-change-in-production" {
		logger.Fatal("JWT_SECRET must be set to a strong unique secret — refusing to start with an insecure value")
	}

	logger.WithFields(map[string]interface{}{
		"port":        port,
		"db_host":     dbHost,
		"db_port":     dbPort,
		"db_name":     dbName,
		"mqtt_broker": mqttBroker,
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

	mqttClient := mqtt.NewMQTTClient(mqttBroker, mqttClientID, serviceName, mqttUsername, mqttPassword, logger)
	if err := mqttClient.Connect(); err != nil {
		logger.Fatalf("Failed to connect to MQTT broker: %v", err)
	}
	defer mqttClient.Disconnect()
	logger.Info("MQTT client connected")

	emailSender := email.NewSender(email.Config{
		Host:       getEnv("SMTP_HOST", ""),
		Port:       getEnv("SMTP_PORT", "587"),
		User:       getEnv("SMTP_USER", ""),
		Password:   getEnv("SMTP_PASSWORD", ""),
		From:       getEnv("SMTP_FROM", ""),
		AppBaseURL: getEnv("APP_BASE_URL", "http://localhost:5173"),
	}, logger)

	redisClient := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", getEnv("REDIS_HOST", "localhost"), getEnv("REDIS_PORT", "6379")),
		Password: getEnv("REDIS_PASSWORD", ""),
		DB:       0,
	})
	if err := redisClient.Ping(context.Background()).Err(); err != nil {
		logger.Warnf("Redis unavailable (%v) — token blacklist disabled", err)
		redisClient = nil
	} else {
		logger.Info("Redis connected")
	}

	authRepo := repository.NewAuthRepository(db)
	authService := service.NewAuthService(authRepo, jwtSecret, mqttClient, emailSender, redisClient, db, logger)
	authHandler := handler.NewAuthHandler(authService, logger)
	logger.Info("Dependencies initialized")

	router := gin.New()
	router.Use(sharedMiddleware.RecoveryMiddleware(logger))
	router.Use(sharedMiddleware.RequestIDMiddleware())
	router.Use(sharedMiddleware.LoggerMiddleware(logger))
	router.Use(sharedMiddleware.SecurityHeadersMiddleware())
	router.Use(sharedMiddleware.MaxBodySizeMiddleware(1 * 1024 * 1024)) // 1 MB

	router.GET("/health/live", health.LiveHandler(serviceName))
	router.GET("/health/ready", health.ReadyHandler(serviceName,
		postgresCheck(db),
		redisCheck(redisClient),
	))

	v1 := router.Group("/api/v1")
	{
		v1.POST("/register", authHandler.Register)
		v1.POST("/login", authHandler.Login)
		v1.POST("/refresh", authHandler.RefreshToken)
		v1.POST("/logout", authHandler.Logout)
		v1.POST("/verify", authHandler.VerifyEmail)
		v1.POST("/resend-verification", authHandler.ResendVerification)
		v1.POST("/forgot-password", authHandler.ForgotPassword)
		v1.POST("/reset-password", authHandler.ResetPassword)
		v1.GET("/validate", authHandler.ValidateToken)

		protected := v1.Group("")
		protected.Use(sharedMiddleware.AuthMiddleware(jwtSecret))
		protected.Use(sharedMiddleware.BlacklistCheckMiddleware(redisClient))
		{
			protected.GET("/me", authHandler.GetMe)
		}
	}

	logger.Infof("Auth Service starting on port %s", port)
	if err := server.Run(":"+port, router, logger); err != nil {
		logger.Errorf("Server error: %v", err)
	}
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
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}
