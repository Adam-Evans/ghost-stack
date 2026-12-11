// Package mail sends plain-text email: over SMTP in production, or into the
// log in development so sign-in links work with no mail server.
package mail

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// SMTP sends through a server given as smtp://user:pass@host:587. Port 587
// upgrades with STARTTLS; credentials are only sent over TLS or to localhost.
type SMTP struct {
	addr string
	auth smtp.Auth
	from string
}

// NewSMTP parses rawURL and returns a sender that writes From: from.
func NewSMTP(rawURL, from string) (*SMTP, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "smtp" || u.Host == "" {
		return nil, fmt.Errorf("mail: SMTP_URL must look like smtp://user:pass@host:587")
	}
	if from == "" {
		return nil, fmt.Errorf("mail: MAIL_FROM is required with SMTP_URL")
	}
	host := u.Hostname()
	addr := u.Host
	if u.Port() == "" {
		addr = net.JoinHostPort(host, "587")
	}
	s := &SMTP{addr: addr, from: from}
	if u.User != nil {
		pass, _ := u.User.Password()
		s.auth = smtp.PlainAuth("", u.User.Username(), pass, host)
	}
	return s, nil
}

// Send delivers one message.
func (s *SMTP) Send(ctx context.Context, to, subject, body string) error {
	if strings.ContainsAny(to+subject, "\r\n") {
		return fmt.Errorf("mail: header injection attempt") // a newline would start a new header
	}
	msg := "From: " + s.from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"Date: " + time.Now().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
		strings.ReplaceAll(body, "\n", "\r\n")
	done := make(chan error, 1)
	go func() { done <- smtp.SendMail(s.addr, s.auth, s.from, []string{to}, []byte(msg)) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Log writes messages to the log instead of sending them. Use it only in
// development: a sign-in link in a log is a key to that account.
type Log struct{ Logger *slog.Logger }

// Send logs the message.
func (l Log) Send(ctx context.Context, to, subject, body string) error {
	l.Logger.InfoContext(ctx, "email (not sent: dev mailer)", "to", to, "subject", subject, "body", body)
	return nil
}
