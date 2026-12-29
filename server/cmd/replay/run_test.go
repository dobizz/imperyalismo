package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/match/ruleset"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

const contentDir = "../../../content"

// fastClock makes a match tick 20 times as fast as in the game.
type fastClock struct{ start time.Time }

const speed = 50

func (c fastClock) Now() time.Time { return c.start.Add(time.Since(c.start) * speed) }

func (fastClock) After(d time.Duration) <-chan time.Time { return time.After(d / speed) }

// reserve is a command that the match accepts whatever the amount is.
func reserve(t *testing.T, amount int64) []byte {
	t.Helper()
	payload, err := proto.Marshal(&pb.Command{Intention: &pb.Command_SetReserve{SetReserve: &pb.SetReserve{Amount: amount}}})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// play stores a match of two nations with the real rules and data, runs it on a real host and gives it commands. Between two
// of them pass some ticks, and between two snapshots and hashes as many as in config, or as in the game if that is 0.
func play(t *testing.T, s *store.Store, commands int, pause kernel.Tick, config match.HostConfig) store.MatchID {
	t.Helper()
	set, err := content.Load(os.DirFS(contentDir))
	if err != nil {
		t.Fatal(err)
	}
	player, err := s.SignIn(t.Context(), store.Identity{Issuer: "test", Subject: "host"}, "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateMatch(t.Context(), store.NewMatch{
		Name: "Test match", Host: player.ID, DurationDays: 7, EndTick: 3_024_000, MaxSeats: 2, RulesetVersion: ruleset.Version,
		ContentHash: set.Hash[:], Seed: []byte("sixteen byte seed"), BotLevels: []string{"easy"},
	}, func(int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartMatch(t.Context(), id, ruleset.Version, set.Hash[:], func(store.Match, []byte) (map[int]string, error) {
		return map[int]string{1: "venice", 2: "france"}, nil
	}); err != nil {
		t.Fatal(err)
	}

	config.Store, config.Rules, config.Clock, config.LeaseTime = s, ruleset.New(set), fastClock{time.Now()}, 10*time.Minute
	host := match.NewHost(config)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { host.Run(ctx); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	var running *match.Running
	wait := func(what string, happened func() bool) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); !happened(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("still waiting for %s", what)
			}
		}
	}
	wait("the match to run", func() (ok bool) { running, ok = host.Match(id); return ok })
	for n := range commands {
		receipt, err := running.Submit(
			t.Context(), kernel.Seat(n%2+1), store.SourceWeb, kernel.CommandID{byte(n + 1)}, reserve(t, int64(1000+n)), //nolint:gosec // Few.
		)
		if err != nil {
			t.Fatal(err)
		}
		wait("the command to run", func() bool { return running.Tick() >= receipt.Tick+pause })
	}
	return id
}

// never is a SnapshotEvery that no match reaches, so that it has only the snapshots of its start and its end.
const never kernel.Tick = 1 << 40

// around returns the tick of a command, that of the last recorded hash before it, and that of the first one that knows it. The
// verifier uses the hashes of the snapshots and those of the log, and which of them comes first depends on how fast the match ran.
func around(t *testing.T, pool *pgxpool.Pool, sequence int) (tick, before, first int64) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `
		WITH hashes AS (SELECT tick FROM match_snapshots UNION SELECT tick FROM match_state_hashes)
		SELECT tick, (SELECT max(tick) FROM hashes WHERE tick < c.tick), (SELECT min(tick) FROM hashes WHERE tick >= c.tick)
		FROM match_commands c WHERE seq = $1`, sequence).Scan(&tick, &before, &first); err != nil {
		t.Fatal(err)
	}
	return tick, before, first
}

// This is the check of task P10-04 with nothing replaced: in a match that a server has run and stored, one command is altered to
// another that the rules accept just as well.
func TestReplayFindsASingleAlteredCommand(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		pause  kernel.Tick
		config match.HostConfig
	}{
		// Usually, because on a slow machine the match can come to tick 300, and then the log has a hash too.
		"found by a snapshot": {5, match.HostConfig{SnapshotEvery: 10}},
		// Always, because between any two commands the log has a hash and there is no snapshot, however slow the machine is.
		"found by the log of hashes": {12, match.HostConfig{SnapshotEvery: never, HashEvery: 10}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			findAlteredCommand(t, tt.pause, tt.config)
		})
	}
}

func findAlteredCommand(t *testing.T, pause kernel.Tick, every match.HostConfig) {
	t.Helper()
	pool := storetest.New(t)
	id := play(t, store.New(pool), 6, pause, every)
	replay := func() (string, error) {
		var out bytes.Buffer
		cfg := config.Config{ContentDir: contentDir, DatabaseURL: config.Secret(pool.Config().ConnString())}
		err := run(t.Context(), []string{string(id)}, cfg, &out, slog.New(slog.DiscardHandler))
		return out.String(), err
	}
	out, err := replay()
	if err != nil || !strings.Contains(out, "replayed from the seed\n") || !strings.Contains(out, "no difference\n") ||
		strings.Contains(out, "not checked") {
		t.Fatalf("as it was: %v\n%s", err, out)
	}

	// The last command of its seat: a later one would set the reserve again, perhaps before the next hash.
	const altered = 5
	tick, before, first := around(t, pool, altered)
	if tag, err := pool.Exec(t.Context(), "UPDATE match_commands SET payload = $1 WHERE seq = $2", reserve(t, 2000), altered); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("altered %d commands, %v", tag.RowsAffected(), err)
	}
	out, err = replay()
	if !errors.Is(err, errDiffers) {
		t.Fatalf("altered: %v\n%s", err, out)
	}
	for _, want := range []string{
		fmt.Sprintf("the last at tick %d\n", before), fmt.Sprintf("first difference: tick %d\n", first),
		fmt.Sprintf("command %d for tick %d from seat 1 by web, ID 05000000-", altered, tick),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// This is the case of issue #69. A later command sets the same reserve again before the next snapshot, so only the hash that
// is recorded every 300 ticks shows that the first one was altered.
func TestReplayFindsACommandThatALaterOneReplaced(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	// Commands 1 and 3 are from seat 1, at least 620 ticks apart, so there is always a hash in between, and no snapshot.
	id := play(t, store.New(pool), 3, 310, match.HostConfig{SnapshotEvery: never})
	replay := func() (string, error) {
		var out bytes.Buffer
		cfg := config.Config{ContentDir: contentDir, DatabaseURL: config.Secret(pool.Config().ConnString())}
		err := run(t.Context(), []string{string(id)}, cfg, &out, slog.New(slog.DiscardHandler))
		return out.String(), err
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if tag, err := pool.Exec(t.Context(), sql, args...); err != nil || tag.RowsAffected() == 0 {
			t.Fatalf("%s: %d rows, %v", sql, tag.RowsAffected(), err)
		}
	}
	if out, err := replay(); err != nil || !strings.Contains(out, "no difference\n") {
		t.Fatalf("as it was: %v\n%s", err, out)
	}
	// Usually 0 and 300, but later if the match ran on for long before it got the command.
	tick, before, first := around(t, pool, 1)
	exec("UPDATE match_commands SET payload = $1 WHERE seq = 1", reserve(t, 2000))
	out, err := replay()
	if !errors.Is(err, errDiffers) {
		t.Fatalf("altered: %v\n%s", err, out)
	}
	for _, want := range []string{
		fmt.Sprintf("the last at tick %d\n", before), fmt.Sprintf("first difference: tick %d\n", first),
		"can be the cause: 1\n", fmt.Sprintf("    command 1 for tick %d from seat 1 ", tick),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	// Without these hashes, as in a match from before they were recorded, nothing shows it.
	exec("DELETE FROM match_state_hashes")
	if out, err := replay(); err != nil || !strings.Contains(out, "equal hashes: 2,") {
		t.Errorf("with the snapshots only: %v\n%s", err, out)
	}
}

// What a server removes 90 days after the end of a match must not look as if somebody had altered it, at no point in between.
func TestReplayOfAClearedMatch(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	id := play(t, s, 3, 12, match.HostConfig{SnapshotEvery: 10, HashEvery: 10})
	replay := func() (string, error) {
		var out bytes.Buffer
		cfg := config.Config{ContentDir: contentDir, DatabaseURL: config.Secret(pool.Config().ConnString())}
		err := run(t.Context(), []string{string(id)}, cfg, &out, slog.New(slog.DiscardHandler))
		return out.String(), err
	}
	if _, err := pool.Exec(t.Context(), "UPDATE matches SET status = 'finished', finished_at = now() - interval '91 days'"); err != nil {
		t.Fatal(err)
	}
	if out, err := replay(); err != nil || !strings.Contains(out, "no difference\n") {
		t.Fatalf("before: %v\n%s", err, out)
	}
	for step := 1; ; step++ {
		removed, err := s.ClearMatch(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := replay(); !errors.Is(err, match.ErrCleared) || errors.Is(err, errDiffers) || out != "" {
			t.Errorf("after step %d, which removed %+v: %v\n%s", step, removed, err, out)
		}
		if removed == (store.Cleared{}) {
			if step != 3 {
				t.Errorf("%d steps, want 3: the snapshots, the rest of the log, and nothing", step)
			}
			break
		}
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	d := &match.Difference{
		Tick: 40, Recorded: []byte{0xab}, Err: errors.New("a bug\nand its stack"),
		Suspects: make([]store.Command, maxSuspects+7),
	}
	d.Suspects[0].Payload = []byte("SECRET")
	got := report(match.Verdict{From: 30, Uncovered: 3, Difference: d})
	for _, want := range []string{
		"from the snapshot at tick 30", "equal hashes: none", "not checked: 3", "first difference: tick 40", "reason: a bug\n",
		"recorded hash: ab\n", "can be the cause: 57\n", "and 7 more\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "stack") || strings.Contains(got, "SECRET") || strings.Contains(got, "replayed hash") {
		t.Errorf("too much in:\n%s", got)
	}
}

type fullDisk struct{}

var errFull = errors.New("the disk is full")

func (fullDisk) Write([]byte) (int, error) { return 0, errFull }

func TestCannotTell(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	good := config.Config{ContentDir: contentDir, DatabaseURL: config.Secret(pool.Config().ConnString())}
	noContent, emptyContent, noDatabase := good, good, good
	noContent.ContentDir = "missing"
	emptyContent.ContentDir = t.TempDir()
	noDatabase.DatabaseURL = "postgres://host:bad"
	const id = "00000000-0000-4000-8000-000000000000"
	for name, tt := range map[string]struct {
		args []string
		cfg  config.Config
		want error // Nil for any.
	}{
		"no match given":  {nil, good, errUsage},
		"too much":        {[]string{id, id}, good, errUsage},
		"no content":      {[]string{id}, noContent, os.ErrNotExist},
		"empty content":   {[]string{id}, emptyContent, nil},
		"bad database":    {[]string{id}, noDatabase, nil},
		"no such match":   {[]string{id}, good, store.ErrNotFound},
		"not even a UUID": {[]string{"x"}, good, nil},
	} {
		err := run(t.Context(), tt.args, tt.cfg, io.Discard, slog.New(slog.DiscardHandler))
		if err == nil || errors.Is(err, errDiffers) || tt.want != nil && !errors.Is(err, tt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	played := play(t, store.New(pool), 1, 5, match.HostConfig{SnapshotEvery: 10})
	if err := run(t.Context(), []string{string(played)}, good, fullDisk{}, slog.New(slog.DiscardHandler)); !errors.Is(err, errFull) {
		t.Errorf("a report that nobody gets: %v", err)
	}
}
