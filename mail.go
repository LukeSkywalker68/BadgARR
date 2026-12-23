package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Mailer sends sign-in codes.
type Mailer interface {
	SendCode(ctx context.Context, to, code string) error
}

// messenger sends other plain text emails: an invitation, for one.
type messenger interface {
	SendMessage(ctx context.Context, to, subject string, lines []string) error
}

// signupMailer says in the email that a code is for a new account.
type signupMailer interface {
	SendSignupCode(ctx context.Context, to, code string) error
}

// logMailer is used when no SMTP server is set: the code goes to the
// container log (docker logs badgarr), which is enough to sign in on a
// server you run yourself.
type logMailer struct{}

func (logMailer) SendCode(_ context.Context, to, code string) error {
	slog.Warn("no SMTP server set: sign-in code written to the log instead of emailed", "to", to, "code", code)
	return nil
}

// SendMessage only notes that there was something to send: a message is not
// needed to sign in, and an invitation's link is a secret.
func (logMailer) SendMessage(_ context.Context, to, subject string, _ []string) error {
	slog.Warn("no SMTP server set: email not sent", "to", to, "subject", subject)
	return nil
}

type smtpMailer struct {
	cfg *Config
	// dial opens the plain connection (port 465 adds TLS on top); nil
	// dials SMTP_HOST. Tests point it at a fake relay.
	dial func(ctx context.Context, addr string) (net.Conn, error)
}

// errPlainSMTP: a code is a key to an account, so it never travels
// unencrypted to a relay on another machine unless the owner allows it.
var errPlainSMTP = errors.New("does not offer STARTTLS, so sign-in codes would travel unencrypted; use port 465, a relay with STARTTLS, or allow it in Settings › Connections › Email (SMTP_ALLOW_PLAINTEXT=1 in Docker)")

// localHost says whether host is this machine.
func localHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && ip.Unmap().IsLoopback()
}

// signature ends the email. It names Badgarr's address only if a fixed
// one is set (Config.BaseURL): the address a request came in on is made up
// by whoever asks for a code, and could point someone else's code at a
// look-alike site.
func signature(c *Config) string {
	if c.BaseURL == nil {
		return "Badgarr"
	}
	return "Badgarr — " + c.BaseURL.String()
}

func (m smtpMailer) SendCode(ctx context.Context, to, code string) error {
	return m.send(ctx, to, "Your Badgarr sign-in code: "+code, []string{
		"Your Badgarr sign-in code is:",
		"",
		"    " + code,
		"",
		"It works for 10 minutes. If you did not ask for it, ignore this email.",
		"",
		signature(m.cfg),
	})
}

// SendSignupCode sends the code that confirms a new account's address.
func (m smtpMailer) SendSignupCode(ctx context.Context, to, code string) error {
	return m.send(ctx, to, "Confirm your email for Badgarr: "+code, []string{
		"Welcome to Badgarr. To confirm your email address and finish your account,",
		"enter this code on the sign-up page:",
		"",
		"    " + code,
		"",
		"It works for 10 minutes. If you did not sign up, ignore this email: no account",
		"is made without the code.",
		"",
		signature(m.cfg),
	})
}

// SendMessage sends lines with Badgarr's signature below them.
func (m smtpMailer) SendMessage(ctx context.Context, to, subject string, lines []string) error {
	return m.send(ctx, to, subject, append(append([]string(nil), lines...), "", signature(m.cfg)))
}

// send sends one plain text email.
func (m smtpMailer) send(ctx context.Context, to, subject string, lines []string) error {
	c := m.cfg
	msg := strings.Join(append([]string{
		"From: Badgarr <" + c.SMTPFrom + ">",
		"To: " + to,
		"Subject: " + subject,
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"",
	}, lines...), "\r\n")
	addr := net.JoinHostPort(c.SMTPHost, strconv.Itoa(c.SMTPPort))
	dial := m.dial
	if dial == nil {
		d := net.Dialer{Timeout: 15 * time.Second}
		dial = func(ctx context.Context, addr string) (net.Conn, error) { return d.DialContext(ctx, "tcp", addr) }
	}
	conn, err := dial(ctx, addr)
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", addr, err)
	}
	if c.SMTPPort == 465 { // implicit TLS
		tc := tls.Client(conn, &tls.Config{ServerName: c.SMTPHost, MinVersion: tls.VersionTLS12})
		tc.SetDeadline(time.Now().Add(15 * time.Second))
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return fmt.Errorf("connecting to %s: %w", addr, err)
		}
		conn = tc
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
		} else if !c.SMTPAllowPlaintext && !localHost(c.SMTPHost) {
			// Before MAIL FROM: nothing of the message has been sent.
			return fmt.Errorf("the mail server %s %w", addr, errPlainSMTP)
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
