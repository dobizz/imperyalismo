package notify

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// LogSender stands in for a mail server. It only logs that there was an email, and neither to whom nor what it says.
type LogSender struct{ Logger *slog.Logger }

// Send logs that there was an email.
func (s LogSender) Send(ctx context.Context, _ Message) error {
	s.Logger.InfoContext(ctx, "an alert email was not sent, because SMTP_ADDR is not set")
	return nil
}

// SMTP sends emails through a mail server. The connection is encrypted with STARTTLS, unless the server is on this computer.
type SMTP struct {
	host, addr         string
	username, password string
	from               mail.Address
	dial               func(ctx context.Context, network, addr string) (net.Conn, error)
	tls                *tls.Config
	now                func() time.Time
}

// NewSMTP returns a sender for the mail server at addr, such as "smtp.example:587". Without a username it does not sign in.
// from can have a name, as in "Imperyalismo <alerts@play.example>".
func NewSMTP(addr, username, password, from string) (*SMTP, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return nil, errors.New("SMTP_ADDR must be a host and a port")
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return nil, errors.New("MAIL_FROM must be an email address")
	}
	return &SMTP{
		host: host, addr: addr, username: username, password: password, from: *sender,
		dial: new(net.Dialer).DialContext, tls: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}, now: time.Now,
	}, nil
}

// Send sends an email. The answers of the server stay out of the error, because they can repeat the address.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	to, err := mail.ParseAddress(m.To)
	if err != nil || to.Address != m.To || strings.ContainsAny(m.To, "\r\n") {
		return ErrRefused
	}
	conn, err := s.dial(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("connect to the mail server: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return fmt.Errorf("set the time for the mail server: %w", err)
		}
	}
	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return errors.New("the mail server does not greet")
	}
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(s.tls); err != nil {
			return errors.New("the mail server cannot encrypt")
		}
	} else if !isLocal(s.host) {
		return errors.New("the mail server does not offer to encrypt")
	}
	if s.username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.username, s.password, s.host)); err != nil {
			return errors.New("the mail server does not accept SMTP_USERNAME and SMTP_PASSWORD")
		}
	}
	if err := client.Mail(s.from.Address); err != nil {
		return errors.New("the mail server does not accept MAIL_FROM")
	}
	if err := client.Rcpt(to.Address); err != nil {
		return ErrRefused
	}
	body, err := client.Data()
	if err != nil {
		return errors.New("the mail server does not take the email")
	}
	if _, err := body.Write(s.encode(m)); err != nil {
		return errors.New("the email was cut off")
	}
	if err := body.Close(); err != nil {
		return errors.New("the mail server does not take the email")
	}
	_ = client.Quit() // It has the email.
	return nil
}

func isLocal(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// encode writes an email with its headers.
func (s *SMTP) encode(m Message) []byte {
	_, domain, _ := strings.Cut(s.from.Address, "@")
	var b strings.Builder
	for _, header := range [][2]string{
		{"From", s.from.String()},
		{"To", (&mail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", s.now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"List-Unsubscribe", "<" + m.StopURL + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
	} {
		// None of them has a line break. This holds even if that changes.
		b.WriteString(header[0] + ": " + strings.NewReplacer("\r", "", "\n", "").Replace(header[1]) + "\r\n")
	}
	b.WriteString("\r\n" + strings.ReplaceAll(m.Text, "\n", "\r\n"))
	return []byte(b.String())
}
