package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const shutdownTimeout = 10 * time.Second

// app is a server that has bound its address but does not answer requests yet.
type app struct {
	logger   *slog.Logger
	db       *pgxpool.Pool
	server   *http.Server
	listener net.Listener
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	a, err := newApp(ctx, cfg, logger)
	if err != nil {
		return err
	}
	return a.serve(ctx)
}

func newApp(ctx context.Context, cfg config.Config, logger *slog.Logger) (*app, error) {
	// This does not connect, so the server starts and stays alive without a
	// database. /readyz reports whether the database can be reached.
	db, err := store.OpenPool(ctx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return nil, err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("listen on HTTP_ADDR: %w", err)
	}
	return &app{
		logger:   logger,
		db:       db,
		listener: listener,
		server: &http.Server{
			Handler:           httpapi.NewHandler(db),
			ReadHeaderTimeout: 5 * time.Second,
		},
	}, nil
}

// serve answers requests until ctx ends or the server fails, then shuts down.
func (a *app) serve(ctx context.Context) error {
	defer a.db.Close()

	errCh := make(chan error, 1)
	go func() { errCh <- a.server.Serve(a.listener) }()
	a.logger.Info("server listening", "addr", a.listener.Addr().String())

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := a.server.Shutdown(shutdownCtx); err != nil {
		return errors.Join(fmt.Errorf("shut down: %w", err), a.server.Close())
	}
	return nil
}
