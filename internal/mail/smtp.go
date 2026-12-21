// Package mail sends transactional emails strictly through a configured external SMTP relay
// so origin VPS IPs are never exposed in Received mail headers.
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/security"
)

var (
	// ErrSMTPNotConfigured indicates external SMTP relay settings are incomplete or disabled.
	ErrSMTPNotConfigured = errors.New("external SMTP relay is not configured")
	// ErrLocalSMTPRefused blocks loopback/private SMTP hosts to prevent origin IP leakage.
	ErrLocalSMTPRefused = errors.New("direct/loopback SMTP sending is blocked to protect origin IP; configure an external SMTP relay")
)

// Config configures the external SMTP relay connection.
type Config struct {
	Enabled           bool
	Host              string
	Port              int
	Username          string
	Password          string
	From              string
	Timeout           time.Duration
	AllowLocalForTest bool
}

// Sender dispatches transactional messages strictly through an external SMTP relay.
type Sender struct {
	cfg Config
}

// NewSender creates an external-relay SMTP Sender.
func NewSender(cfg Config) *Sender {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.Port <= 0 {
		cfg.Port = 587
	}
	return &Sender{cfg: cfg}
}

// ValidateRelayConfig ensures an external SMTP relay host is valid and will not leak origin IP via local MTA.
func ValidateRelayConfig(cfg Config) error {
	if !cfg.Enabled {
		return ErrSMTPNotConfigured
	}
	host := strings.ToLower(strings.TrimSpace(cfg.Host))
	from := strings.TrimSpace(cfg.From)
	if host == "" || from == "" {
		return ErrSMTPNotConfigured
	}
	if strings.ContainsAny(from, "\r\n") || !strings.Contains(from, "@") {
		return fmt.Errorf("invalid SMTP From address")
	}
	if !cfg.AllowLocalForTest {
		if err := security.ValidatePublicHost(host); err != nil {
			return ErrLocalSMTPRefused
		}
	}
	return nil
}

// Send delivers a single plain-text email strictly through the external SMTP relay.
func (s *Sender) Send(ctx context.Context, to, subject, body string) error {
	if s == nil {
		return ErrSMTPNotConfigured
	}
	if err := ValidateRelayConfig(s.cfg); err != nil {
		return err
	}
	to = strings.TrimSpace(to)
	if to == "" || strings.ContainsAny(to, "\r\n") || !strings.Contains(to, "@") {
		return fmt.Errorf("invalid recipient email")
	}
	subject = sanitizeHeaderLine(subject)

	addr := net.JoinHostPort(strings.TrimSpace(s.cfg.Host), strconv.Itoa(s.cfg.Port))
	dialer := &net.Dialer{Timeout: s.cfg.Timeout}
	if !s.cfg.AllowLocalForTest {
		dialer.Control = security.SafeDialControl
	}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial external SMTP relay: %w", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(s.cfg.Timeout))

	host := strings.TrimSpace(s.cfg.Host)
	tlsCfg := &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
	}
	if !s.cfg.AllowLocalForTest && s.cfg.Port == 465 {
		tlsConn := tls.Client(conn, tlsCfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("SMTP implicit TLS handshake failed: %w", err)
		}
		conn = tlsConn
		defer func() { _ = tlsConn.Close() }()
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("init SMTP client: %w", err)
	}
	defer func() { _ = client.Close() }()

	if s.cfg.Port != 465 || s.cfg.AllowLocalForTest {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("SMTP STARTTLS failed: %w", err)
			}
		} else if !s.cfg.AllowLocalForTest {
			return fmt.Errorf("SMTP relay does not advertise required STARTTLS")
		}
	}

	if s.cfg.Username != "" && s.cfg.Password != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, strings.TrimSpace(s.cfg.Host))
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP auth failed: %w", err)
		}
	}

	if err := client.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("SMTP MAIL FROM: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("SMTP RCPT TO: %w", err)
	}
	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA: %w", err)
	}

	msg := strings.Join([]string{
		"From: " + s.cfg.From,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		strings.ReplaceAll(body, "\r\n", "\n"),
	}, "\r\n")
	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return fmt.Errorf("write SMTP body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("finalize SMTP DATA: %w", err)
	}
	return client.Quit()
}

func sanitizeHeaderLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
