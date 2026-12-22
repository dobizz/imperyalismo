// Package config reads server configuration from environment variables.
package config

import "os"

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
}

// Load reads the configuration, using local development defaults for unset variables.
func Load() Config {
	return Config{
		HTTPAddr:    envOr("HTTP_ADDR", "127.0.0.1:8080"),
		MetricsAddr: envOr("METRICS_ADDR", "127.0.0.1:9464"),
		// Matches docker-compose.yaml.
		DatabaseURL: Secret(envOr("DATABASE_URL",
			"postgres://imperyalismo:imperyalismo@127.0.0.1:5432/imperyalismo?sslmode=disable")),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
