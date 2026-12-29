package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Session is one signed-in browser.
type Session struct {
	// TokenHash identifies the session. The token itself is never stored.
	TokenHash []byte
	UserAgent string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// CreateSession stores a new session. Pass the hash of the token, never the token.
func (s *Store) CreateSession(ctx context.Context, user UserID, tokenHash []byte, userAgent string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, user_agent, expires_at)
		VALUES ($1, $2, nullif($3, ''), $4)`, tokenHash, user, userAgent, expiresAt)
	return wrap("create session", err)
}

// SessionUser returns the account behind a session that is live at the given time, or ErrNotFound
// if the session is unknown, expired or revoked, or the account is not active. A ban therefore takes
// effect at the next request, whoever calls this.
func (s *Store) SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (User, error) {
	user, err := s.SessionAccount(ctx, tokenHash, now)
	if err == nil && user.Status != StatusActive {
		return User{}, wrap("get session", ErrNotFound)
	}
	return user, err
}

// SessionAccount is SessionUser for the few things that a player who is barred may still do: to read why, to appeal, and to sign
// out. Look at the status of the account before you allow anything else.
func (s *Store) SessionAccount(ctx context.Context, tokenHash []byte, now time.Time) (User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT `+userColumns+`
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > $2`, tokenHash, now))
	return user, wrap("get session", err)
}

// Sessions lists a player's live sessions, newest first.
func (s *Store) Sessions(ctx context.Context, user UserID, now time.Time) ([]Session, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT token_hash, coalesce(user_agent, '') AS user_agent, created_at, expires_at
		FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > $2
		ORDER BY created_at DESC, token_hash`, user, now)
	if err != nil {
		return nil, wrap("list sessions", err)
	}
	sessions, err := pgx.CollectRows(rows, pgx.RowToStructByName[Session])
	return sessions, wrap("list sessions", err)
}

// RevokeSession ends one of the player's own sessions. It returns ErrNotFound if the player has no
// such live session, so one player cannot end or probe another's.
func (s *Store) RevokeSession(ctx context.Context, user UserID, tokenHash []byte, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = $3
		WHERE token_hash = $2 AND user_id = $1 AND revoked_at IS NULL AND expires_at > $3`, user, tokenHash, now)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("revoke session", err)
}
