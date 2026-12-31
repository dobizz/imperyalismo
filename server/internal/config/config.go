// Package config reads server configuration from environment variables.
package config

import (
	"os"
	"strings"
)

const redacted = "[REDACTED]"

// Secret is a string that must not appear in logs or error messages. Every
// standard way to print or encode it gives a placeholder; call Reveal for the value.
type Secret string

// Reveal returns the secret value.
func (s Secret) Reveal() string { return string(s) }

// String implements fmt.Stringer.
func (Secret) String() string { return redacted }

// GoString implements fmt.GoStringer, which %#v uses.
func (Secret) GoString() string { return redacted }

// MarshalText implements encoding.TextMarshaler, which JSON and slog use.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Config holds the settings the game server needs at startup.
type Config struct {
	// HTTPAddr is the listen address, for example "127.0.0.1:8080".
	HTTPAddr string
	// MetricsAddr is the listen address for Prometheus metrics. Keep it private.
	MetricsAddr string
	// DatabaseURL is the PostgreSQL connection string. It contains a password.
	DatabaseURL Secret
	// PublicURL is the address of the game in the browser, without a slash at the end.
	PublicURL string
	// OIDCIssuer is the login service, exactly as it names itself in its tokens.
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret Secret
	// MCPURL is the address where AI agents connect, as they know it. There is no such address while it is empty, which is the
	// default. See docs/runbooks/agents.md.
	MCPURL string
	// ContentDir is the directory with the game data.
	ContentDir string
	// PayPal is empty while payments are off, which is the default.
	PayPal PayPal
	// BillingCatalogue is the path of a JSON file with everything for sale.
	BillingCatalogue string
	// SMTPAddr is the host and port of the mail server for alerts. Without it alerts by email are only logged.
	SMTPAddr     string
	SMTPUsername string
	SMTPPassword Secret
	// MailFrom is the sender of emails.
	MailFrom string
}

// PayPal identifies an app in PayPal's developer dashboard. See docs/runbooks/payments.md.
type PayPal struct {
	// Environment is "sandbox" or "live". Only live moves real money.
	Environment  string
	ClientID     string
	ClientSecret Secret
	WebhookID    string
	MerchantID   string
}

// Load reads the configuration, using local development defaults for unset variables.
func Load() Config {
	return Config{
		HTTPAddr:    envOr("HTTP_ADDR", "127.0.0.1:8080"),
		MetricsAddr: envOr("METRICS_ADDR", "127.0.0.1:9464"),
		// Matches docker-compose.yaml.
		DatabaseURL: Secret(envOr("DATABASE_URL",
			"postgres://imperyalismo:imperyalismo@127.0.0.1:5432/imperyalismo?sslmode=disable")),
		PublicURL: strings.TrimRight(envOr("PUBLIC_URL", "http://localhost:5173"), "/"),
		// Match deploy/keycloak/realm-imperyalismo.json.
		OIDCIssuer:       envOr("OIDC_ISSUER", "http://localhost:8081/realms/imperyalismo"),
		OIDCClientID:     envOr("OIDC_CLIENT_ID", "imperyalismo-server"),
		OIDCClientSecret: Secret(envOr("OIDC_CLIENT_SECRET", "local-dev-only")),
		MCPURL:           os.Getenv("MCP_URL"),
		// For commands started in server/, like those in the Makefile.
		ContentDir: envOr("CONTENT_DIR", "../content"),
		PayPal: PayPal{
			Environment:  envOr("PAYPAL_ENVIRONMENT", "sandbox"),
			ClientID:     os.Getenv("PAYPAL_CLIENT_ID"),
			ClientSecret: Secret(os.Getenv("PAYPAL_CLIENT_SECRET")),
			WebhookID:    os.Getenv("PAYPAL_WEBHOOK_ID"),
			MerchantID:   os.Getenv("PAYPAL_MERCHANT_ID"),
		},
		BillingCatalogue: os.Getenv("BILLING_CATALOGUE"),
		SMTPAddr:         os.Getenv("SMTP_ADDR"),
		SMTPUsername:     os.Getenv("SMTP_USERNAME"),
		SMTPPassword:     Secret(os.Getenv("SMTP_PASSWORD")),
		MailFrom:         os.Getenv("MAIL_FROM"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
