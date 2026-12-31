package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNameTaken reports a display name that another player has, or one that looks like it. The index
// users_display_name_key decides what looks alike.
var ErrNameTaken = errors.New("display name is taken")

// UserID identifies a player. It is a UUID.
type UserID string

// StatusActive is the status of an account in good standing. Any other status bars the player.
const StatusActive = "active"

// The status of an account while a sanction bars it. See standing.
const (
	StatusSuspended = "suspended"
	StatusBanned    = "banned"
)

// Identity is how a login provider names a person. Email is not part of it, because providers can
// hide or reuse addresses.
type Identity struct {
	Issuer  string
	Subject string
}

// User is a player's account.
type User struct {
	ID UserID
	// DisplayName is empty until the player chooses one.
	DisplayName string
	// Email is contact data only and may be empty.
	Email  string
	Locale string
	Role   string
	// Status is [StatusActive] unless a sanction bars the player now, or an operator has set another one.
	Status    string
	CreatedAt time.Time
}

const userColumns = `u.id, coalesce(u.display_name, ''), coalesce(u.email, ''), u.locale, u.role, ` + standing + `, u.created_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.DisplayName, &u.Email, &u.Locale, &u.Role, &u.Status, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// SignIn returns the account of an identity, creating it at the first login. It records the time
// and, if the provider gave one, the current email address.
//
// It does not judge the account's status: the caller must refuse a banned or suspended player.
func (s *Store) SignIn(ctx context.Context, identity Identity, email string) (User, error) {
	user, err := s.signInExisting(ctx, identity, email)
	if !errors.Is(err, ErrNotFound) {
		return user, wrap("sign in", err)
	}
	if err := s.createUser(ctx, identity); err != nil {
		return User{}, wrap("create user", err)
	}
	user, err = s.signInExisting(ctx, identity, email)
	return user, wrap("sign in", err)
}

func (s *Store) signInExisting(ctx context.Context, identity Identity, email string) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `
		UPDATE users u
		SET last_seen_at = now(), email = coalesce(nullif($3, ''), u.email)
		FROM user_identities i
		WHERE i.issuer = $1 AND i.subject = $2 AND u.id = i.user_id
		RETURNING `+userColumns, identity.Issuer, identity.Subject, email))
}

// createUser makes an account for an identity, unless a simultaneous login has just done so.
func (s *Store) createUser(ctx context.Context, identity Identity) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			WITH created AS (INSERT INTO users DEFAULT VALUES RETURNING id)
			INSERT INTO user_identities (issuer, subject, user_id)
			SELECT $1, $2, id FROM created`, identity.Issuer, identity.Subject)
		return err
	})
	if violates(err, "user_identities_pkey") {
		return nil // The failed statement also undid its new user.
	}
	return err
}

// User returns an account, or ErrNotFound.
func (s *Store) User(ctx context.Context, id UserID) (User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, id))
	return user, wrap("get user", err)
}

// UserOf returns the account of an identity, or ErrNotFound. Unlike [Store.SignIn] it creates none and records nothing.
func (s *Store) UserOf(ctx context.Context, identity Identity) (User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT `+userColumns+` FROM users u JOIN user_identities i ON i.user_id = u.id
		WHERE i.issuer = $1 AND i.subject = $2`, identity.Issuer, identity.Subject))
	return user, wrap("get user of identity", err)
}

// SetDisplayName gives a player a name. It returns ErrNameTaken if another player has a name
// like it, and ErrNotFound if there is no such player.
func (s *Store) SetDisplayName(ctx context.Context, id UserID, name string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET display_name = $2 WHERE id = $1`, id, name)
	switch {
	case violates(err, "users_display_name_key"):
		return ErrNameTaken
	case err == nil && tag.RowsAffected() == 0:
		return ErrNotFound
	}
	return wrap("set display name", err)
}

// wrap adds what was being done to an error, and keeps nil as nil.
func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", doing, err)
}
