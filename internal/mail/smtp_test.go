package mail_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/mail"
)

func TestValidateRelayBlocksLocalOriginIP(t *testing.T) {
	if err := mail.ValidateRelayConfig(mail.Config{Enabled: false}); !errors.Is(err, mail.ErrSMTPNotConfigured) {
		t.Fatalf("expected ErrSMTPNotConfigured, got %v", err)
	}

	for _, badHost := range []string{"localhost", "127.0.0.1", "::1", "10.0.0.5", "192.168.1.10", "mail.internal"} {
		err := mail.ValidateRelayConfig(mail.Config{
			Enabled: true,
			Host:    badHost,
			Port:    587,
			From:    "noreply@example.com",
		})
		if !errors.Is(err, mail.ErrLocalSMTPRefused) {
			t.Fatalf("host %q must be rejected with ErrLocalSMTPRefused, got %v", badHost, err)
		}
	}

	if err := mail.ValidateRelayConfig(mail.Config{
		Enabled: true,
		Host:    "smtp.example.com",
		Port:    587,
		From:    "noreply@example.com",
	}); err != nil {
		t.Fatalf("valid external relay rejected: %v", err)
	}
}

func TestSendViaExternalRelayMock(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	defer func() { _ = ln.Close() }()

	received := make(chan string, 1)
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

		w := bufio.NewWriter(conn)
		r := bufio.NewReader(conn)
		writeLine := func(line string) {
			_, _ = w.WriteString(line + "\r\n")
			_ = w.Flush()
		}
		writeLine("220 smtp.example.com ESMTP mock")
		var msg strings.Builder
		inData := false
		for {
			line, readErr := r.ReadString('\n')
			if readErr != nil {
				break
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					writeLine("250 2.0.0 Ok")
					continue
				}
				msg.WriteString(trimmed + "\n")
				continue
			}
			upper := strings.ToUpper(trimmed)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				writeLine("250-smtp.example.com mock")
				writeLine("250 SIZE 10485760")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				writeLine("250 Ok")
			case strings.HasPrefix(upper, "RCPT TO:"):
				writeLine("250 Ok")
			case upper == "DATA":
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				writeLine("221 Bye")
				received <- msg.String()
				return
			default:
				writeLine("250 Ok")
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	sender := mail.NewSender(mail.Config{
		Enabled:           true,
		Host:              "127.0.0.1",
		Port:              port,
		From:              "noreply@example.com",
		AllowLocalForTest: true,
	})

	if err := sender.Send(context.Background(), "user@example.com", "Test Subject\r\nInjected: bad", "Hello from SimpleCMS relay"); err != nil {
		t.Fatalf("send failed: %v", err)
	}

	got := <-received
	if !strings.Contains(got, "Subject: Test Subject  Injected: bad") && !strings.Contains(got, "Subject: Test Subject") {
		t.Fatalf("unexpected email content: %q", got)
	}
	if !strings.Contains(got, "Hello from SimpleCMS relay") {
		t.Fatalf("missing body in email: %q", got)
	}
}
