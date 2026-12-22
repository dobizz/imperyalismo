// Package config reads server configuration from environment variables.
package config

import "os"

// Config holds the settings the game server needs at startup.
type Config struct {
	// HTTPAddr is the listen address, for example "127.0.0.1:8080".
	HTTPAddr string
}

// Load reads the configuration, using local development defaults for unset variables.
func Load() Config {
	return Config{HTTPAddr: envOr("HTTP_ADDR", "127.0.0.1:8080")}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
