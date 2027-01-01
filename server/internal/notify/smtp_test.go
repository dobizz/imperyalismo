package notify

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// mailServer answers one connection, and keeps what it was told. refuse is the command that it does not accept.
type mailServer struct {
	addr, refuse string
	secure       *tls.Config // Nil if it does not encrypt.
	heard        chan string
}

func newMailServer(t *testing.T, refuse string, secure *tls.Config) *mailServer {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	s := &mailServer{addr: listener.Addr().String(), refuse: refuse, secure: secure, heard: make(chan string, 1)}
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			s.heard <- s.talk(conn)
			_ = conn.Close()
		}
	}()
	return s
}

func (s *mailServer) talk(conn net.Conn) string {
	var heard strings.Builder
	lines := bufio.NewReader(conn)
	say := func(text string) { _, _ = io.WriteString(conn, text+"\r\n") }
	if s.refuse == "GREETING" {
		say("554 go away")
		return ""
	}
	say("220 ready")
	encrypted, data := false, false
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return heard.String()
		}
		heard.WriteString(line)
		word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case data && line == ".\r\n":
			data = false
			if s.refuse == "BODY" {
				say("554 no")
			} else {
				say("250 taken")
			}
		case data:
		case word == s.refuse:
			say("550 not for alice@example.com")
		case word == "EHLO" && s.secure != nil && !encrypted:
			say("250-hello\r\n250 STARTTLS")
		case word == "EHLO":
			say("250-hello\r\n250 AUTH PLAIN")
		case word == "STARTTLS":
			say("220 go")
			secured := tls.Server(conn, s.secure)
			conn, lines, encrypted = secured, bufio.NewReader(secured), true
		case word == "AUTH":
			say("235 welcome")
		case word == "DATA":
			data = true
			say("354 go")
		case word == "QUIT":
			say("221 bye")
			return heard.String()
		default:
			say("250 ok")
		}
	}
}

func TestSMTP(t *testing.T) {
	t.Parallel()
	server := newMailServer(t, "", nil)
	s, err := NewSMTP(server.addr, "user", "hunter2", "Imperyalismo <alerts@play.example>")
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return noon }
	m := Message{To: "alice@example.com", Subject: "News\r\nBcc: eve@example.com", Text: "One\n.\nTwo\n", StopURL: "https://play.example/alerts/stop#TOKEN"}
	if err := s.Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	heard := wait.Receive(t, time.Minute, "the end of the mail", server.heard)
	_, data, _ := strings.Cut(heard, "DATA\r\n")
	data, _, _ = strings.Cut(data, "\r\n.\r\nQUIT")
	got, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatalf("%v in %s", err, heard)
	}
	body, _ := io.ReadAll(got.Body)
	if string(body) != "One\r\n..\r\nTwo" { // The dot is doubled on the way.
		t.Errorf("the text is %q", body)
	}
	for header, want := range map[string]string{
		"From": `"Imperyalismo" <alerts@play.example>`, "To": "<alice@example.com>", "Bcc": "",
		"List-Unsubscribe": "<https://play.example/alerts/stop#TOKEN>", "Date": "Tue, 12 Jan 2027 12:00:00 +0000",
		"Auto-Submitted": "auto-generated", "Content-Type": "text/plain; charset=utf-8",
	} {
		if got.Header.Get(header) != want {
			t.Errorf("%s is %q, want %q", header, got.Header.Get(header), want)
		}
	}
	if !strings.Contains(heard, "AUTH PLAIN") || !strings.Contains(heard, "RCPT TO:<alice@example.com>\r\n") || strings.Count(heard, "RCPT") != 1 {
		t.Errorf("the server heard %s", heard)
	}
}

func TestSMTPEncrypts(t *testing.T) {
	t.Parallel()
	site := httptest.NewTLSServer(http.NotFoundHandler()) // Only for its certificate.
	defer site.Close()
	send := func(server *mailServer, trusted bool) error {
		s, err := NewSMTP("example.com:587", "", "", "alerts@play.example")
		if err != nil {
			t.Fatal(err)
		}
		if trusted {
			s.tls.RootCAs = x509.NewCertPool()
			s.tls.RootCAs.AddCert(site.Certificate())
		}
		s.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != "example.com:587" {
				t.Errorf("dials %s", addr)
			}
			return new(net.Dialer).DialContext(ctx, network, server.addr)
		}
		return s.Send(t.Context(), Message{To: "alice@example.com"})
	}
	secure := &tls.Config{Certificates: site.TLS.Certificates, MinVersion: tls.VersionTLS12}
	good := newMailServer(t, "", secure)
	if err := send(good, true); err != nil {
		t.Error(err)
	}
	if heard := wait.Receive(t, time.Minute, "the end of the encrypted mail", good.heard); !strings.Contains(heard, "STARTTLS\r\nEHLO") || strings.Contains(heard, "AUTH") {
		t.Errorf("the server heard %s", heard)
	}
	for name, server := range map[string]*mailServer{"unknown certificate": newMailServer(t, "", secure), "in the clear": newMailServer(t, "", nil)} {
		if err := send(server, false); err == nil || !strings.Contains(err.Error(), "encrypt") {
			t.Errorf("%s: %v", name, err)
		}
		if heard := wait.Receive(t, time.Minute, "the end of the refused mail", server.heard); strings.Contains(heard, "RCPT") {
			t.Errorf("%s: the server heard %s", name, heard)
		}
	}
}

func TestSMTPFailures(t *testing.T) {
	t.Parallel()
	for command, refused := range map[string]bool{"GREETING": false, "AUTH": false, "MAIL": false, "RCPT": true, "DATA": false, "BODY": false} {
		s, err := NewSMTP(newMailServer(t, command, nil).addr, "user", "hunter2", "alerts@play.example")
		if err != nil {
			t.Fatal(err)
		}
		err = s.Send(t.Context(), Message{To: "alice@example.com"})
		if err == nil || errors.Is(err, ErrRefused) != refused || strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s refused: %v", command, err)
		}
	}
	silent, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSMTP(silent.Addr().String(), "", "", "alerts@play.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"", "nobody", "a@example.com\r\nBcc: b@example.com", "A <a@example.com>", "a@example.com, b@example.com"} {
		if err := s.Send(t.Context(), Message{To: to}); !errors.Is(err, ErrRefused) {
			t.Errorf("%q: %v", to, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := s.Send(ctx, Message{To: "alice@example.com"}); err == nil {
		t.Error("a server that says nothing holds up the rest")
	}
	_ = silent.Close()
	if err := s.Send(t.Context(), Message{To: "alice@example.com"}); err == nil {
		t.Error("sent without a server")
	}
	for _, bad := range [][2]string{{"smtp.example", "a@example.com"}, {":25", "a@example.com"}, {"smtp.example:25", ""}} {
		if _, err := NewSMTP(bad[0], "", "", bad[1]); err == nil {
			t.Errorf("%v is accepted", bad)
		}
	}
}

func TestLogSenderHidesTheEmail(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	err := LogSender{slog.New(slog.NewTextHandler(&logs, nil))}.Send(t.Context(), Message{To: "alice@example.com", Text: "war", StopURL: "TOKEN"})
	if err != nil || !strings.Contains(logs.String(), "SMTP_ADDR") || strings.Contains(logs.String(), "alice") || strings.Contains(logs.String(), "TOKEN") {
		t.Errorf("%v, the log is %s", err, logs.String())
	}
}
