package email

import (
	"fmt"
	"net/smtp"

	"github.com/sirupsen/logrus"
)

type Sender interface {
	SendVerification(to, token string) error
	SendPasswordReset(to, token string) error
}

type Config struct {
	Host       string
	Port       string
	User       string
	Password   string
	From       string
	AppBaseURL string // e.g. "http://localhost:5173" — used to build clickable links in emails
}

// SMTPSender sends emails via SMTP (TLS/STARTTLS on port 587).
type SMTPSender struct {
	cfg  Config
	auth smtp.Auth
}

// NewSender returns an SMTPSender when an SMTP host is configured,
// or a LogSender that only logs when it is not.
// If credentials are provided PlainAuth is used; otherwise nil auth is used
// (suitable for local catch-all servers like MailHog that need no authentication).
func NewSender(cfg Config, logger *logrus.Logger) Sender {
	if cfg.Host == "" {
		logger.Warn("SMTP not configured — email sending disabled (using log-only stub)")
		return &LogSender{logger: logger, appBaseURL: cfg.AppBaseURL}
	}
	var auth smtp.Auth
	if cfg.User != "" && cfg.Password != "" {
		auth = smtp.PlainAuth("", cfg.User, cfg.Password, cfg.Host)
	}
	return &SMTPSender{cfg: cfg, auth: auth}
}

func (s *SMTPSender) send(to, subject, body string) error {
	addr := fmt.Sprintf("%s:%s", s.cfg.Host, s.cfg.Port)
	msg := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		s.cfg.From, to, subject, body,
	)
	return smtp.SendMail(addr, s.auth, s.cfg.From, []string{to}, []byte(msg))
}

func (s *SMTPSender) SendVerification(to, token string) error {
	link := fmt.Sprintf("%s/verify-email?token=%s", s.cfg.AppBaseURL, token)
	body := fmt.Sprintf(
		"Hi,\n\nPlease verify your email address by clicking the link below:\n\n  %s\n\nThis link expires in 24 hours.\n\nIf you did not create an account, you can safely ignore this email.",
		link,
	)
	return s.send(to, "Verify your email address", body)
}

func (s *SMTPSender) SendPasswordReset(to, token string) error {
	link := fmt.Sprintf("%s/reset-password?token=%s", s.cfg.AppBaseURL, token)
	body := fmt.Sprintf(
		"Hi,\n\nClick the link below to reset your password:\n\n  %s\n\nThis link expires in 1 hour.\n\nIf you did not request a password reset, you can safely ignore this email.",
		link,
	)
	return s.send(to, "Reset your password", body)
}

// LogSender is used when SMTP is not configured; it logs the intent instead of sending.
type LogSender struct {
	logger     *logrus.Logger
	appBaseURL string
}

func (s *LogSender) SendVerification(to, token string) error {
	link := fmt.Sprintf("%s/verify-email?token=%s", s.appBaseURL, token)
	s.logger.WithFields(logrus.Fields{"to": to, "link": link}).Info("[EMAIL STUB] SendVerification")
	return nil
}

func (s *LogSender) SendPasswordReset(to, token string) error {
	link := fmt.Sprintf("%s/reset-password?token=%s", s.appBaseURL, token)
	s.logger.WithFields(logrus.Fields{"to": to, "link": link}).Info("[EMAIL STUB] SendPasswordReset")
	return nil
}

