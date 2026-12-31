package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	defaults := Config{ //nolint:gosec // Local container password.
		HTTPAddr:    "127.0.0.1:8080",
		MetricsAddr: "127.0.0.1:9464",
		DatabaseURL: "postgres://imperyalismo:imperyalismo@127.0.0.1:5432/imperyalismo?sslmode=disable",

		PublicURL:        "http://localhost:5173",
		OIDCIssuer:       "http://localhost:8081/realms/imperyalismo",
		OIDCClientID:     "imperyalismo-server",
		OIDCClientSecret: "local-dev-only",
		ContentDir:       "../content",
		PayPal:           PayPal{Environment: "sandbox"},
	}
	overrides := Config{
		HTTPAddr:    "127.0.0.1:1",
		MetricsAddr: "127.0.0.1:2",
		DatabaseURL: "postgres://db.example/game",

		PublicURL:        "https://play.example",
		OIDCIssuer:       "https://id.example",
		OIDCClientID:     "client",
		OIDCClientSecret: "s3cret",
		MCPURL:           "https://play.example/mcp",
		ContentDir:       "/content",

		PayPal:           PayPal{Environment: "live", ClientID: "a", ClientSecret: "b", WebhookID: "c", MerchantID: "d"},
		BillingCatalogue: "/etc/catalogue.json",

		SMTPAddr: "smtp.example:587", SMTPUsername: "e", SMTPPassword: "f", MailFrom: "alerts@play.example",
	}
	tests := []struct {
		name string
		env  Config
		want Config
	}{
		{"defaults", Config{}, defaults},
		{"overrides", overrides, overrides},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HTTP_ADDR", tt.env.HTTPAddr)
			t.Setenv("METRICS_ADDR", tt.env.MetricsAddr)
			t.Setenv("DATABASE_URL", tt.env.DatabaseURL.Reveal())
			t.Setenv("PUBLIC_URL", tt.env.PublicURL)
			t.Setenv("OIDC_ISSUER", tt.env.OIDCIssuer)
			t.Setenv("OIDC_CLIENT_ID", tt.env.OIDCClientID)
			t.Setenv("OIDC_CLIENT_SECRET", tt.env.OIDCClientSecret.Reveal())
			t.Setenv("MCP_URL", tt.env.MCPURL)
			t.Setenv("CONTENT_DIR", tt.env.ContentDir)
			t.Setenv("PAYPAL_ENVIRONMENT", tt.env.PayPal.Environment)
			t.Setenv("PAYPAL_CLIENT_ID", tt.env.PayPal.ClientID)
			t.Setenv("PAYPAL_CLIENT_SECRET", tt.env.PayPal.ClientSecret.Reveal())
			t.Setenv("PAYPAL_WEBHOOK_ID", tt.env.PayPal.WebhookID)
			t.Setenv("PAYPAL_MERCHANT_ID", tt.env.PayPal.MerchantID)
			t.Setenv("BILLING_CATALOGUE", tt.env.BillingCatalogue)
			t.Setenv("SMTP_ADDR", tt.env.SMTPAddr)
			t.Setenv("SMTP_USERNAME", tt.env.SMTPUsername)
			t.Setenv("SMTP_PASSWORD", tt.env.SMTPPassword.Reveal())
			t.Setenv("MAIL_FROM", tt.env.MailFrom)
			if got := Load(); got != tt.want {
				t.Fatalf("Load() did not match: HTTPAddr = %q, MetricsAddr = %q, DatabaseURL = %q",
					got.HTTPAddr, got.MetricsAddr, got.DatabaseURL.Reveal())
			}
		})
	}
}

func TestPublicURLHasNoTrailingSlash(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://play.example/")
	if got := Load().PublicURL; got != "https://play.example" {
		t.Errorf("PublicURL = %q", got)
	}
}

func TestSecretIsNeverPrinted(t *testing.T) {
	const value = "hunter2"
	cfg := Config{DatabaseURL: value, PayPal: PayPal{ClientSecret: value}, SMTPPassword: value}

	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("x", "url", cfg.DatabaseURL, "cfg", cfg)
	slog.New(slog.NewTextHandler(&logs, nil)).Info("x", "url", cfg.DatabaseURL, "cfg", cfg)

	outputs := map[string]string{
		"json": string(encoded),
		"slog": logs.String(),
		"%v":   fmt.Sprintf("%v", cfg),
		"%+v":  fmt.Sprintf("%+v", cfg),
		"%#v":  fmt.Sprintf("%#v", cfg),
		"%q":   fmt.Sprintf("%q", cfg.DatabaseURL),
	}
	for name, out := range outputs {
		if strings.Contains(out, value) || !strings.Contains(out, redacted) {
			t.Errorf("%s output is not redacted: %s", name, out)
		}
	}
	if got := cfg.DatabaseURL.Reveal(); got != value {
		t.Errorf("Reveal() = %q, want %q", got, value)
	}
}
