package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTimeout applies unless the connection string sets connect_timeout.
const connectTimeout = 5 * time.Second

// errInvalidURL deliberately drops the parser's own error, which can repeat
// parts of the connection string and therefore the password.
var errInvalidURL = errors.New("database URL is not a valid PostgreSQL connection string")

// OpenPool creates a connection pool. It checks the connection string but does
// not connect: connections open on first use, so the caller can start while the
// database is down. Close the pool when done.
func OpenPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errInvalidURL
	}
	setConnectTimeout(cfg.ConnConfig)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	return pool, nil
}

func setConnectTimeout(cfg *pgx.ConnConfig) {
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = connectTimeout
	}
}
