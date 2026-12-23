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

var errUsage = errors.New("usage: e2edb create|drop DATABASE_URL [DATABASE_URL], or e2edb premium DATABASE_URL USER_ID")

// testName is the only kind of name accepted, so a mistake cannot touch a developer's data.
var testName = regexp.MustCompile(`^imperyalismo_e2e_[a-z0-9_]+$`)

// run creates and migrates, or drops, the database that each URL names, or lets a player pick a nation.
func run(ctx context.Context, args []string) error {
	if len(args) == 3 && args[0] == "premium" {
		return premium(ctx, args[1], args[2])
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

// premium lets a player of a test database pick a nation.
func premium(ctx context.Context, databaseURL, user string) error {
	if _, err := testDatabase(databaseURL); err != nil {
		return err
	}
	pool, err := store.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	err = billing.NewEntitlements(store.New(pool)).Grant(ctx, store.UserID(user), billing.NationPick, "browser test", time.Now(), 0)
	if errors.Is(err, store.ErrDuplicate) {
		return nil // Given in an earlier test on the same database.
	}
	return err
}

func execute(ctx context.Context, databaseURL, sql string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, sql)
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
