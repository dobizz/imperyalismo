package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/match/ruleset"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

var (
	errUsage   = errors.New("usage: replay MATCH_ID")
	errDiffers = errors.New("the match is not what its command log gives")
)

// maxSuspects is how many commands a report names at most.
const maxSuspects = 50

func run(ctx context.Context, args []string, cfg config.Config, out io.Writer, logger *slog.Logger) error {
	if len(args) != 1 {
		return errUsage
	}
	root, err := os.OpenRoot(cfg.ContentDir)
	if err != nil {
		return fmt.Errorf("load CONTENT_DIR: %w", err)
	}
	defer func() { _ = root.Close() }()
	set, err := content.Load(root.FS())
	if err != nil {
		return fmt.Errorf("load CONTENT_DIR: %w", err)
	}
	pool, err := store.OpenPool(ctx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return err
	}
	defer pool.Close()

	verdict, err := match.Verify(ctx, store.New(pool), ruleset.New(set), store.MatchID(args[0]), logger)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(out, report(verdict)); err != nil {
		return err
	}
	if verdict.Difference != nil {
		return errDiffers
	}
	return nil
}

// report describes a verdict. It leaves out what commands say and what the state holds, which are secret during a match.
func report(v match.Verdict) string {
	var b strings.Builder
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(&b, format+"\n", args...) }
	if v.Rebuilt {
		line("replayed from the seed")
	} else {
		line("replayed from the snapshot at tick %d, because older commands are gone", v.From)
	}
	if v.Hashes > 0 {
		line("equal hashes: %d, the last at tick %d", v.Hashes, v.Tick)
	} else {
		line("equal hashes: none")
	}
	if v.Uncovered > 0 {
		line("commands after the last recorded hash, not checked: %d", v.Uncovered)
	}
	d := v.Difference
	if d == nil {
		line("no difference")
		return b.String()
	}
	line("first difference: tick %d", d.Tick)
	if d.Err != nil {
		reason, _, _ := strings.Cut(d.Err.Error(), "\n") // Without the stack of a panic.
		line("  reason: %s", reason)
	}
	line("  recorded hash: %x", d.Recorded)
	if d.Replayed != nil {
		line("  replayed hash: %x", d.Replayed)
	}
	line("  commands that can be the cause: %d", len(d.Suspects))
	for i, c := range d.Suspects {
		if i == maxSuspects {
			line("    and %d more", len(d.Suspects)-i)
			break
		}
		line("    command %d for tick %d from seat %d by %s, ID %s", c.Sequence, c.Tick, c.Seat, c.Source, c.ID)
	}
	return b.String()
}
