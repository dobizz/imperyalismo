package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

var errUsage = errors.New("usage: e2edb create|drop DATABASE_URL [DATABASE_URL], e2edb premium|moderator|agents DATABASE_URL USER_ID, " +
	"or e2edb shorten DATABASE_URL MATCH_ID TICKS")

// testName is the only kind of name accepted, so a mistake cannot touch a developer's data.
var testName = regexp.MustCompile(`^imperyalismo_e2e_[a-z0-9_]+$`)

// run creates and migrates, or drops, the database that each URL names, lets a player pick a nation or connect agents, makes one
// a moderator, or makes a match short.
func run(ctx context.Context, args []string) error {
	if len(args) == 3 && args[0] == "premium" {
		return grant(ctx, args[1], args[2], billing.NationPick)
	}
	if len(args) == 3 && args[0] == "agents" {
		return grant(ctx, args[1], args[2], billing.MCPAccess)
	}
	if len(args) == 3 && args[0] == "moderator" {
		return moderator(ctx, args[1], args[2])
	}
	if len(args) == 4 && args[0] == "shorten" {
		return shorten(ctx, args[1], args[2], args[3])
	}
	if len(args) < 2 || (args[0] != "create" && args[0] != "drop") {
		return errUsage
	}
	for _, databaseURL := range args[1:] {
		u, err := testDatabase(databaseURL)
		if err != nil {
			return err
		}
		name := u.Path[1:]
		// Databases are created and dropped from the maintenance database.
		u.Path = "/postgres"
		if args[0] == "drop" {
			err = execute(ctx, u.String(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		} else if err = execute(ctx, u.String(), "CREATE DATABASE "+name); err == nil {
			err = migrate(ctx, databaseURL)
		}
		if err != nil {
			return fmt.Errorf("%s %s: %w", args[0], name, err)
		}
	}
	return nil
}

// testDatabase parses the URL of a database of the tests, and refuses any other.
func testDatabase(databaseURL string) (*url.URL, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || len(u.Path) < 2 || !testName.MatchString(u.Path[1:]) {
		return nil, errors.New("the database name must start with imperyalismo_e2e_")
	}
	return u, nil
}

// grant gives a player of a test database what the game would sell.
func grant(ctx context.Context, databaseURL, user string, key billing.Key) error {
	if _, err := testDatabase(databaseURL); err != nil {
		return err
	}
	pool, err := store.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	err = billing.NewEntitlements(store.New(pool)).Grant(ctx, store.UserID(user), key, "browser test", time.Now(), 0)
	if errors.Is(err, store.ErrDuplicate) {
		return nil // Given in an earlier test on the same database.
	}
	return err
}

// moderator gives a player of a test database the tools of moderators.
func moderator(ctx context.Context, databaseURL, user string) error {
	if _, err := testDatabase(databaseURL); err != nil {
		return err
	}
	pool, err := store.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return store.New(pool).SetRole(ctx, store.UserID(user), store.RoleModerator)
}

// shorten makes a match of a test database that has not started end after some ticks. The shortest one lasts a week otherwise.
func shorten(ctx context.Context, databaseURL, match, ticks string) error {
	if _, err := testDatabase(databaseURL); err != nil {
		return err
	}
	return execute(ctx, databaseURL,
		"UPDATE matches SET end_tick = $1::text::bigint WHERE id = $2::text::uuid AND status = 'lobby' AND end_tick IS NOT NULL", ticks, match)
}

func execute(ctx context.Context, databaseURL, sql string, args ...any) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, sql, args...)
	return errors.Join(err, conn.Close(ctx))
}

func migrate(ctx context.Context, databaseURL string) error {
	m, err := store.NewMigrator(databaseURL)
	if err != nil {
		return err
	}
	_, err = m.Up(ctx)
	return errors.Join(err, m.Close())
}
