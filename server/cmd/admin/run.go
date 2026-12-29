package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

var errUsage = errors.New(`usage: admin COMMAND

  grant USER_ID KEY DAYS   give a player a paid right
    KEY   nation_pick, infinite_match or mcp_access
    DAYS  1 to 3650, or "forever"
  paused                   list the matches that a server paused, and why. This is secret
  resume MATCH_ID          let a paused match go on, see docs/runbooks/paused-match.md
  role USER_ID ROLE        make an account a player, a moderator or an admin, see docs/runbooks/moderation.md`)

const maxDays = 3650

func run(ctx context.Context, args []string, out io.Writer, databaseURL string) error {
	var command func(*store.Store) error
	switch {
	case len(args) == 4 && args[0] == "grant":
		lasting, err := duration(args[3])
		if err != nil {
			return err
		}
		command = func(s *store.Store) error { return grant(ctx, s, args[1], args[2], lasting, args[3], out) }
	case len(args) == 1 && args[0] == "paused":
		command = func(s *store.Store) error { return paused(ctx, s, out) }
	case len(args) == 2 && args[0] == "resume":
		command = func(s *store.Store) error { return resume(ctx, s, args[1], out) }
	case len(args) == 3 && args[0] == "role" && slices.Contains([]string{store.RolePlayer, store.RoleModerator, store.RoleAdmin}, args[2]):
		command = func(s *store.Store) error { return setRole(ctx, s, store.UserID(args[1]), args[2], out) }
	default:
		return errUsage
	}
	pool, err := store.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return command(store.New(pool))
}

// duration reads a number of days, or returns 0 for "forever".
func duration(text string) (time.Duration, error) {
	if text == "forever" {
		return 0, nil
	}
	days, err := strconv.Atoi(text)
	if err != nil || days < 1 || days > maxDays {
		return 0, errUsage
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

func grant(ctx context.Context, s *store.Store, id, right string, lasting time.Duration, days string, out io.Writer) error {
	user, key, now := store.UserID(id), billing.Key(right), time.Now()
	source := "admin:" + now.UTC().Format(time.RFC3339Nano)
	if err := billing.NewEntitlements(s).Grant(ctx, user, key, source, now, lasting); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "granted %s to %s for %s\n", key, user, map[bool]string{true: "ever", false: days + " days"}[lasting == 0])
	return err
}

func paused(ctx context.Context, s *store.Store, out io.Writer) error {
	list, err := s.OpenPauses(ctx)
	if err != nil {
		return err
	}
	for _, p := range list {
		if _, err := fmt.Fprintf(out, "%s paused at tick %d on %s: %s\n", p.Match, p.Tick, p.At.UTC().Format(time.RFC3339), p.Details); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "%d paused\n", len(list))
	return err
}

func resume(ctx context.Context, s *store.Store, id string, out io.Writer) error {
	if err := s.ResumeMatch(ctx, store.MatchID(id)); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "resumed %s\n", id)
	return err
}

func setRole(ctx context.Context, s *store.Store, user store.UserID, role string, out io.Writer) error {
	if err := s.SetRole(ctx, user, role); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "%s has the role %s\n", user, role)
	return err
}
