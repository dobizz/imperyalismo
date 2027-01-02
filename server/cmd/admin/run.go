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
  end MATCH_ID             end a match that is suspended, for good and without results, see docs/runbooks/suspended-match.md
  suspended                list the matches that wait for a server with their rules or game data
  paused                   list the matches that a server paused, and why. This is secret
  resume MATCH_ID          let a paused match go on, see docs/runbooks/paused-match.md
  role USER_ID ROLE        make an account a player, a moderator or an admin, see docs/runbooks/moderation.md`)

const maxDays = 3650

// action is a command with its arguments. Whatever it changes, the store writes to the audit trail in the same transaction.
type action func(ctx context.Context, s *store.Store, out io.Writer) error

// commands reads the arguments of each command. TestEveryChangeIsInTheAuditTrail runs all of them, and fails for a new one until
// it knows how to run it.
var commands = map[string]func(args []string) (action, error){
	"grant": func(args []string) (action, error) {
		if len(args) != 3 {
			return nil, errUsage
		}
		lasting, err := duration(args[2])
		return func(ctx context.Context, s *store.Store, out io.Writer) error {
			return grant(ctx, s, args[0], args[1], lasting, args[2], out)
		}, err
	},
	"end": func(args []string) (action, error) {
		if len(args) != 1 {
			return nil, errUsage
		}
		return func(ctx context.Context, s *store.Store, out io.Writer) error { return end(ctx, s, args[0], out) }, nil
	},
	"suspended": func(args []string) (action, error) {
		if len(args) != 0 {
			return nil, errUsage
		}
		return suspended, nil
	},
	"paused": func(args []string) (action, error) {
		if len(args) != 0 {
			return nil, errUsage
		}
		return paused, nil
	},
	"resume": func(args []string) (action, error) {
		if len(args) != 1 {
			return nil, errUsage
		}
		return func(ctx context.Context, s *store.Store, out io.Writer) error { return resume(ctx, s, args[0], out) }, nil
	},
	"role": func(args []string) (action, error) {
		if len(args) != 2 || !slices.Contains([]string{store.RolePlayer, store.RoleModerator, store.RoleAdmin}, args[1]) {
			return nil, errUsage
		}
		return func(ctx context.Context, s *store.Store, out io.Writer) error {
			return setRole(ctx, s, store.UserID(args[0]), args[1], out)
		}, nil
	},
}

func run(ctx context.Context, args []string, out io.Writer, databaseURL string) error {
	if len(args) == 0 || commands[args[0]] == nil {
		return errUsage
	}
	command, err := commands[args[0]](args[1:])
	if err != nil {
		return err
	}
	pool, err := store.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return command(ctx, store.New(pool), out)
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

func suspended(ctx context.Context, s *store.Store, out io.Writer) error {
	list, err := s.SuspendedMatches(ctx)
	if err != nil {
		return err
	}
	for _, m := range list {
		if _, err := fmt.Fprintf(out, "%s suspended at tick %d since %s: it needs rules %s with content %x\n",
			m.ID, m.Tick, m.Since.UTC().Format(time.RFC3339), m.Needs.Version, m.Needs.ContentHash); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "%d suspended\n", len(list))
	return err
}

func end(ctx context.Context, s *store.Store, id string, out io.Writer) error {
	if err := s.EndSuspendedMatch(ctx, store.MatchID(id)); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "ended %s\n", id)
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
