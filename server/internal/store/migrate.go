package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/dobizz/imperyalismo/server/migrations"
)

// Migrator changes the database schema. It holds an advisory lock while it works,
// so two processes that migrate at the same time do not interfere.
type Migrator struct {
	provider *goose.Provider
}

// NewMigrator prepares the embedded migrations. It does not connect yet.
// Close the migrator when done.
func NewMigrator(databaseURL string) (*Migrator, error) {
	return newMigrator(databaseURL, migrations.FS)
}

func newMigrator(databaseURL string, files fs.FS) (*Migrator, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, errInvalidURL
	}
	setConnectTimeout(cfg)
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("create migration lock: %w", err)
	}
	db := stdlib.OpenDB(*cfg)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("load migrations: %w", err), db.Close())
	}
	return &Migrator{provider: provider}, nil
}

// Close releases the database connections.
func (m *Migrator) Close() error { return m.provider.Close() }

// Up applies every pending migration and returns the names of the files it
// applied. If one fails, the names of those applied before it are still returned.
func (m *Migrator) Up(ctx context.Context) ([]string, error) {
	results, err := m.provider.Up(ctx)
	if partial, ok := errors.AsType[*goose.PartialError](err); ok {
		results = partial.Applied
	}
	names := make([]string, 0, len(results))
	for _, r := range results {
		names = append(names, path.Base(r.Source.Path))
	}
	if err != nil {
		return names, fmt.Errorf("migrate up: %w", err)
	}
	return names, nil
}

// Down rolls back the newest applied migration and returns its file name, or ""
// when nothing is left to roll back.
func (m *Migrator) Down(ctx context.Context) (string, error) {
	result, err := m.provider.Down(ctx)
	if errors.Is(err, goose.ErrNoNextVersion) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("migrate down: %w", err)
	}
	return path.Base(result.Source.Path), nil
}
