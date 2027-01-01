package state

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	mathrand "math/rand/v2"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// childDatabase and childMatch tell a copy of this test program that it is the server to kill.
const (
	childDatabase = "RECOVERY_TEST_DATABASE"
	childMatch    = "RECOVERY_TEST_MATCH"
)

// fastClock makes a match tick 40 times as fast as in the game.
type fastClock struct{ start time.Time }

const speed = 40

func (c fastClock) Now() time.Time { return c.start.Add(time.Since(c.start) * speed) } //nolint:forbidigo // Only in tests.

func (fastClock) After(d time.Duration) <-chan time.Time { return time.After(d / speed) } //nolint:forbidigo // As above.

// marchRules are the real rules with the command of these tests, which production code does not know.
func marchRules(t *testing.T) match.Rules {
	set := realContent()
	return match.Rules{
		Version: "1", ContentHash: set.Hash[:],
		New: func(setup match.Setup) (match.Game, error) {
			if want := fullMatch(); !bytes.Equal(setup.Seed, want.Seed) || !maps.Equal(setup.Seats, want.Seats) {
				return nil, fmt.Errorf("the match has seats %v and seed %q", setup.Seats, setup.Seed)
			}
			return newTestMatch(t), nil
		},
		Restore: func(snapshot []byte, _ kernel.Tick) (match.Game, error) { return restore(snapshot, set, decodeMarch) },
	}
}

// serve runs the match and gives it orders, as fast as it takes them. It writes the ID of each order that
// the match has confirmed to out, and stops when ctx ends or after so many orders.
func serve(ctx context.Context, t *testing.T, s *store.Store, id store.MatchID, orders int, out io.Writer) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	host := match.NewHost(match.HostConfig{
		Store: s, Rules: marchRules(t), Clock: fastClock{time.Now()}, SnapshotEvery: 40, LeaseTime: 10 * time.Minute, //nolint:forbidigo // As above.
		Logger: slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
	stopped := make(chan struct{})
	go func() { host.Run(ctx); close(stopped) }()
	config := fullMatch()
	nations := slices.Sorted(maps.Values(config.Seats)) // Their units are in this order.
	first := uint32(firstUnit(newTestMatch(t)))
	waiting := time.Now() //nolint:forbidigo // As above.
	var err error
	for n := 0; n < orders && ctx.Err() == nil; {
		if time.Since(waiting) > 15*time.Second { //nolint:forbidigo // As above.
			t.Errorf("the match takes no orders, the last error is %v", err)
			break
		}
		running, ok := host.Match(id)
		if !ok {
			<-time.After(time.Millisecond) //nolint:forbidigo // As above.
			continue
		}
		seat := kernel.Seat(n%kernel.MaxSeats + 1)                        //nolint:gosec // At most 16.
		unit := first + uint32(slices.Index(nations, config.Seats[seat])) //nolint:gosec // At most 16.
		order := kernel.CommandID{}
		_, _ = rand.Read(order[:])
		_, err = running.Submit(ctx, seat, store.SourceBot, order, binary.BigEndian.AppendUint32(nil, unit))
		if err == nil {
			n++
			waiting = time.Now() //nolint:forbidigo // As above.
			_, _ = fmt.Fprintln(out, store.CommandID(order))
		}
	}
	cancel()
	wait.Receive(t, time.Minute, "the host to stop", stopped)
}

// TestServerToKill is not a test of its own, but the program that TestKilledServerLosesNothing starts.
func TestServerToKill(t *testing.T) {
	database := os.Getenv(childDatabase)
	if database == "" {
		return
	}
	pool, err := store.OpenPool(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	serve(t.Context(), t, store.New(pool), store.MatchID(os.Getenv(childMatch)), 1_000_000, os.Stdout)
}

// startRealMatch stores a match of 16 nations that has left the lobby.
func startRealMatch(t *testing.T, s *store.Store) store.MatchID {
	t.Helper()
	config := fullMatch()
	host, err := s.SignIn(t.Context(), store.Identity{Issuer: "test", Subject: "host"}, "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateMatch(t.Context(), store.NewMatch{
		Name: "Test match", Host: host.ID, MaxSeats: kernel.MaxSeats, RulesetVersion: "1",
		ContentHash: config.Content.Hash[:], Seed: config.Seed, BotLevels: slices.Repeat([]string{"easy"}, kernel.MaxSeats-1),
	}, func(int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	nations := map[int]string{}
	for seat, key := range config.Seats {
		nations[int(seat)] = key
	}
	if err := s.StartMatch(t.Context(), id, "1", config.Content.Hash[:], func(store.Match, []byte) (map[int]string, error) {
		return nations, nil
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// runAndKill starts a server in a process of its own, kills that process at a random point and returns
// the orders that the server had confirmed.
func runAndKill(t *testing.T, database string, id store.MatchID) (confirmed []string) {
	t.Helper()
	var logs bytes.Buffer
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestServerToKill$") //nolint:gosec // This program.
	child.Env = append(os.Environ(), childDatabase+"="+database, childMatch+"="+string(id))
	child.Stderr = &logs
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	// After some confirmed orders, or none, and then anywhere in what the server does next.
	after := mathrand.IntN(60) //nolint:gosec // Any point will do.
	lines := bufio.NewScanner(out)
	for len(confirmed) < after && lines.Scan() {
		confirmed = append(confirmed, lines.Text())
	}
	<-time.After(time.Duration(mathrand.IntN(30_000)) * time.Microsecond) //nolint:gosec,forbidigo // As above.
	if err := child.Process.Kill(); err != nil {
		t.Errorf("the server had ended by itself: %v\n%s", err, &logs)
	}
	for lines.Scan() {
		confirmed = append(confirmed, lines.Text())
	}
	var ended *exec.ExitError
	wait.Done(t, time.Minute, "the killed server to end", func() { err = child.Wait() })
	if !errors.As(err, &ended) || ended.Exited() {
		t.Errorf("the server was not killed: %v\n%s", err, &logs)
	}
	if strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("the server reported errors:\n%s", &logs)
	}
	t.Logf("killed after %d orders", len(confirmed))
	return confirmed
}

// This is the check of task P2-11.
func TestKilledServerLosesNothing(t *testing.T) {
	pool := storetest.New(t)
	s := store.New(pool)
	id := startRealMatch(t, s)
	var confirmed []string
	for range 10 {
		confirmed = append(confirmed, runAndKill(t, pool.Config().ConnString(), id)...)
		// Nobody waits here for the lease of the dead server to run out.
		if _, err := pool.Exec(t.Context(), "UPDATE match_leases SET expires_at = now()"); err != nil {
			t.Fatal(err)
		}
	}
	var last bytes.Buffer
	serve(t.Context(), t, s, id, 20, &last) // Stops in an orderly way.
	confirmed = append(confirmed, strings.Fields(last.String())...)

	straight := newTestMatch(t)
	commands, err := s.CommandsAfter(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string]bool{}
	for _, c := range commands {
		stored[c.ID.String()] = true
		if err := straight.Enqueue(kernel.Command{
			Tick: kernel.Tick(c.Tick), Sequence: kernel.Sequence(c.Sequence), Seat: kernel.Seat(c.Seat), //nolint:gosec // At most 16.
			ID: kernel.CommandID(c.ID), Payload: c.Payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, order := range confirmed {
		if !stored[order] {
			t.Errorf("order %s was confirmed and is lost", order)
		}
	}

	rows, err := pool.Query(t.Context(), "SELECT tick, state_hash FROM match_snapshots ORDER BY tick")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	snapshots := 0
	for rows.Next() {
		var tick kernel.Tick
		var want []byte
		if err := rows.Scan(&tick, &want); err != nil {
			t.Fatal(err)
		}
		for straight.Tick() < tick {
			if err := straight.Step(); err != nil {
				t.Fatal(err)
			}
			for _, o := range straight.Outcomes() {
				if o.Result != kernel.Accepted {
					t.Errorf("command %d: result %d", o.Sequence, o.Result)
				}
			}
		}
		if got := hash(t, straight); !bytes.Equal(got[:], want) {
			t.Errorf("the state at tick %d is not that of an uninterrupted match", tick)
		}
		snapshots++
	}
	if rows.Err() != nil || snapshots < 2 || straight.Tick() == 0 || len(confirmed) < 20 {
		t.Errorf("%d snapshots up to tick %d, %d orders, %v", snapshots, straight.Tick(), len(confirmed), rows.Err())
	}
	t.Logf("%d orders, %d snapshots, %d ticks", len(commands), snapshots, straight.Tick())
}
