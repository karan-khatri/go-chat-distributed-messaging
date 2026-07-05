package utils

import (
	"io"
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
)

func NewLogger(serviceName string) *logrus.Logger {
	logger := logrus.New()

	logsDir := "logs"
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		logger.Warnf("Failed to create logs directory: %v", err)
	}

	logFile := filepath.Join(logsDir, serviceName+".log")
	file, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		logger.Warnf("Failed to open log file: %v, logging to stdout only", err)
		logger.SetOutput(os.Stdout)
	} else {
		logger.SetOutput(io.MultiWriter(os.Stdout, file))
	}

	logger.SetFormatter(&logrus.JSONFormatter{
		TimestampFormat: "2006-01-02 15:04:05",
	})

	switch os.Getenv("LOG_LEVEL") {
	case "debug":
		logger.SetLevel(logrus.DebugLevel)
	case "warn":
		logger.SetLevel(logrus.WarnLevel)
	case "error":
		logger.SetLevel(logrus.ErrorLevel)
	default:
		logger.SetLevel(logrus.InfoLevel)
	}

	logger = logger.WithFields(logrus.Fields{
		"service": serviceName,
	}).Logger

	return logger
}
