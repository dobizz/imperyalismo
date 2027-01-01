package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

const secret = "hunter2"

// secretValuer resolves to a group only when it is logged.
type secretValuer struct{}

func (secretValuer) LogValue() slog.Value {
	return slog.GroupValue(slog.String("password", secret), slog.String("name", "kept"))
}

func TestSecretsAreRedacted(t *testing.T) {
	tests := []struct {
		name string
		log  func(*slog.Logger)
	}{
		{"token", func(l *slog.Logger) { l.Info("kept", "token", secret) }},
		{"camel case token", func(l *slog.Logger) { l.Info("kept", "accessToken", secret) }},
		{"cookie header", func(l *slog.Logger) { l.Info("kept", "Set-Cookie", secret) }},
		{"authorization", func(l *slog.Logger) { l.Info("kept", "Authorization", "Bearer "+secret) }},
		{"password", func(l *slog.Logger) { l.Info("kept", "db_password", secret) }},
		{"secret", func(l *slog.Logger) { l.Info("kept", "client-secret", secret) }},
		{"ticket", func(l *slog.Logger) { l.Info("kept", "ticket", secret) }},
		{"number", func(l *slog.Logger) { l.Info("kept", "token", 1, "also", "x") }},
		{"With", func(l *slog.Logger) { l.With("token", secret).Info("kept") }},
		{"WithGroup", func(l *slog.Logger) { l.WithGroup("a").WithGroup("b").Info("kept", "token", secret) }},
		{"secret group name", func(l *slog.Logger) { l.WithGroup("cookies").Info("kept", "value", secret) }},
		{"nested group", func(l *slog.Logger) {
			l.Info("kept", slog.Group("request", slog.Group("headers", slog.String("cookie", secret))))
		}},
		{"inside a secret group", func(l *slog.Logger) {
			l.Info("kept", slog.Group("credentials", slog.Group("x", slog.String("value", secret))))
		}},
		{"LogValuer", func(l *slog.Logger) { l.Info("kept", "user", secretValuer{}) }},
		{"http.Header", func(l *slog.Logger) {
			l.Info("kept", "headers", http.Header{"Authorization": {secret}, "Accept": {"kept"}})
		}},
		{"struct in a slice", func(l *slog.Logger) {
			l.Info("kept", "items", []struct{ APIKey string }{{secret}})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			tt.log(NewLogger(&out))
			if got := out.String(); strings.Contains(got, secret) || !strings.Contains(got, redacted) {
				t.Errorf("not redacted: %s", got)
			}
			if !strings.Contains(out.String(), "kept") {
				t.Errorf("harmless values were lost: %s", out.String())
			}
			if !json.Valid(out.Bytes()) {
				t.Errorf("not JSON: %s", out.String())
			}
		})
	}
}

func TestHarmlessValuesAreKept(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value any
		want  string
	}{
		{"text", "nation", "Spain", `"nation":"Spain"`},
		{"error", "error", errors.New("broken"), `"error":"broken"`},
		{"map", "stock", map[string]int64{"grain": 9007199254740993}, `"stock":{"grain":9007199254740993}`},
		{
			"exact number beside a secret", "v",
			map[string]any{"n": int64(9007199254740993), "jwt": "x"},
			`"v":{"jwt":"[REDACTED]","n":9007199254740993}`,
		},
		{"short word inside another", "friendsname", "x", `"friendsname":"x"`},
		{"value that JSON cannot encode", "c", make(chan int), `!ERROR`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			NewLogger(&out).Info("m", tt.key, tt.value)
			if !strings.Contains(out.String(), tt.want) {
				t.Errorf("log = %s, want it to contain %s", out.String(), tt.want)
			}
		})
	}
}

func TestLoggerAddsRequestID(t *testing.T) {
	var out bytes.Buffer
	ctx := context.WithValue(t.Context(), requestKey{}, &request{id: "abc"})
	NewLogger(&out).With("area", "test").InfoContext(ctx, "m")
	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if line["request_id"] != "abc" || line["area"] != "test" || line["level"] != "INFO" {
		t.Errorf("unexpected log line: %s", out.String())
	}

	out.Reset()
	NewLogger(&out).Info("m")
	if strings.Contains(out.String(), "request_id") {
		t.Errorf("request_id outside a request: %s", out.String())
	}
}
