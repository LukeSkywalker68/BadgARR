package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Mailer sends sign-in codes.
type Mailer interface {
	SendCode(ctx context.Context, to, code string) error
}

// logMailer is used when no SMTP server is set: the code goes to the
// container log (docker logs badgarr), which is enough to sign in on a
// server you run yourself.
type logMailer struct{}

func (logMailer) SendCode(_ context.Context, to, code string) error {
	slog.Warn("no SMTP server set: sign-in code written to the log instead of emailed", "to", to, "code", code)
	return nil
}

type smtpMailer struct{ cfg *Config }

func (m smtpMailer) SendCode(ctx context.Context, to, code string) error {
	c := m.cfg
	msg := strings.Join([]string{
		"From: Badgarr <" + c.SMTPFrom + ">",
		"To: " + to,
		"Subject: Your Badgarr sign-in code: " + code,
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Your Badgarr sign-in code is:",
		"",
		"    " + code,
		"",
		"It works for 10 minutes. If you did not ask for it, ignore this email.",
		"",
		"Badgarr — " + c.BaseURL.String(),
	}, "\r\n")
	addr := net.JoinHostPort(c.SMTPHost, strconv.Itoa(c.SMTPPort))
	d := net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if c.SMTPPort == 465 { // implicit TLS
		conn, err = tls.DialWithDialer(&d, "tcp", addr, &tls.Config{ServerName: c.SMTPHost, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", addr, err)
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	cl, err := smtp.NewClient(conn, c.SMTPHost)
	if err != nil {
		conn.Close()
		return err
	}
	defer cl.Close()
	if c.SMTPPort != 465 {
		if ok, _ := cl.Extension("STARTTLS"); ok {
			if err := cl.StartTLS(&tls.Config{ServerName: c.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("STARTTLS: %w", err)
			}
		}
	}
	if c.SMTPUser != "" {
		if err := cl.Auth(smtp.PlainAuth("", c.SMTPUser, c.SMTPPass, c.SMTPHost)); err != nil {
			return fmt.Errorf("SMTP sign-in: %w", err)
		}
	}
	if err := cl.Mail(c.SMTPFrom); err != nil {
		return err
	}
	if err := cl.Rcpt(to); err != nil {
		return err
	}
	wc, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
