package store

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound reports that no matching row exists.
var ErrNotFound = errors.New("not found")

// Store runs the queries. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a Store that uses pool. The caller keeps ownership of the pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// violates reports whether err came from the named constraint or unique index.
func violates(err error, constraint string) bool {
	var answer *pgconn.PgError
	return errors.As(err, &answer) && answer.ConstraintName == constraint
}
