package match

import (
	"bytes"
	"errors"
	"log/slog"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// endlessGames are the rules of testGames for a match without an end.
func endlessGames(t *testing.T) Rules {
	rules := testGames(t)
	begin, restore := rules.New, rules.Restore
	rules.New = func(s Setup) (Game, error) {
		if s.Days != 0 || s.EndTick != 0 {
			t.Errorf("%d days up to tick %d, want no end", s.Days, s.EndTick)
		}
		s.Days, s.EndTick = 7, 3_024_000 // What the others check.
		return begin(s)
	}
	rules.Restore = func(data []byte, end kernel.Tick) (Game, error) {
		if end != 0 {
			t.Errorf("restored a match that ends at %d", end)
		}
		return restore(data, 3_024_000)
	}
	return rules
}

func TestHostPrunesMatchesWithoutAnEnd(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		s.match.DurationDays, s.match.EndTick = 0, 0
		s.prunable = []int{5000, 20}
		calls := func() (n int) {
			s.set(func() { n = s.prunings })
			return n
		}
		v := startServer(t, s, func(c *HostConfig) { c.Rules = endlessGames(t) })
		v.clock.advance(pruneEvery - time.Second)
		if n := calls(); n != 0 {
			t.Errorf("%d attempts within the first hour", n)
		}
		v.clock.advance(time.Second)
		if n := calls(); n != 3 { // Until there is nothing left.
			t.Errorf("%d attempts in the first hour", n)
		}
		v.wantLog(t, "commands=5020")

		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "prune" {
					return errDatabase
				}
				return nil
			}
		})
		v.clock.advance(pruneEvery)
		if n := calls(); n != 4 { // It does not insist.
			t.Errorf("%d attempts in two hours", n)
		}
		v.wantLog(t, "old commands not removed")
		tick := v.running(t).Tick()
		v.ticks(3)
		if got := v.running(t).Tick(); got != tick+3 {
			t.Errorf("the match is at tick %d, want %d", got, tick+3)
		}
		v.stop()
	})
}

func TestHostNeverPrunesTimedMatches(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		v.clock.advance(3 * pruneEvery)
		v.running(t)
		v.stop()
		if s.prunings != 0 {
			t.Errorf("%d attempts", s.prunings)
		}
	})
}

// longMatch is a match without an end on a real database, played without a clock.
type longMatch struct {
	t        *testing.T
	pool     *pgxpool.Pool
	store    *store.Store
	recovery recovery
	game     Game
	commands []store.Command // All that ever were.
}

func newLongMatch(t *testing.T) *longMatch {
	t.Helper()
	pool, id := storedMatch(t)
	m := &longMatch{t: t, pool: pool, store: store.New(pool)}
	m.exec("UPDATE matches SET duration_days = NULL, end_tick = NULL")
	leases, err := m.store.ClaimMatches(t.Context(), "first", endlessGames(t).id(), time.Hour, nil)
	if err != nil || len(leases) != 1 || leases[0].Match != id {
		t.Fatalf("leases %+v, %v", leases, err)
	}
	m.recovery = recovery{store: m.store, rules: endlessGames(t), logger: slog.New(slog.DiscardHandler), lease: leases[0], hashEvery: 2}
	if m.game, err = m.recovery.game(t.Context()); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m *longMatch) exec(sql string, args ...any) {
	m.t.Helper()
	if _, err := m.pool.Exec(m.t.Context(), sql, args...); err != nil {
		m.t.Fatal(err)
	}
}

// play runs some rounds of a command, three ticks and a snapshot, with a hash every other tick.
func (m *longMatch) play(rounds int) {
	m.t.Helper()
	for range rounds {
		id := [16]byte{byte(len(m.commands) + 1)} //nolint:gosec // A test has few.
		receipt, fresh, err := m.game.Reserve(1, kernel.CommandID(id), []byte("ok"))
		if err != nil || !fresh || int(receipt.Sequence) != len(m.commands)+1 {
			m.t.Fatalf("command %d got %+v, fresh: %t, %v", len(m.commands)+1, receipt, fresh, err)
		}
		c := store.Command{
			Sequence: int64(receipt.Sequence), Tick: int64(receipt.Tick), Seat: 1, Source: store.SourceWeb,
			ID: store.CommandID(id), Payload: []byte("ok"),
		}
		if saved, err := m.store.SaveCommands(m.t.Context(), m.recovery.lease, []store.Command{c}); err != nil || len(saved) != 1 {
			m.t.Fatalf("saved %v, %v", saved, err)
		}
		if err := m.game.Commit(receipt.Sequence); err != nil {
			m.t.Fatal(err)
		}
		m.commands = append(m.commands, c)
		for range 3 {
			if err := m.game.Step(); err != nil {
				m.t.Fatal(err)
			}
			if m.game.Tick()%m.recovery.hashEvery != 0 {
				continue
			}
			hash, err := m.recovery.hash(m.game)
			if err != nil {
				m.t.Fatal(err)
			}
			if differ, err := m.store.SaveStateHashes(m.t.Context(), m.recovery.lease, []store.StateHash{hash}); err != nil || len(differ) != 0 {
				m.t.Fatalf("other hashes at %v, %v", differ, err)
			}
		}
		m.save()
	}
}

// save stores a snapshot.
func (m *longMatch) save() {
	m.t.Helper()
	pack, err := m.recovery.capture(m.game)
	if err != nil {
		m.t.Fatal(err)
	}
	snapshot, err := pack()
	if err != nil {
		m.t.Fatal(err)
	}
	if err := m.store.SaveSnapshot(m.t.Context(), m.recovery.lease, snapshot); err != nil {
		m.t.Fatal(err)
	}
}

func (m *longMatch) prune(want int) {
	m.t.Helper()
	if got, err := m.store.PruneCommands(m.t.Context(), m.recovery.lease); err != nil || got != want {
		m.t.Fatalf("removed %d commands, %v, want %d", got, err, want)
	}
}

// recovers starts the match again and compares it with one that has all commands and that nothing disturbed.
func (m *longMatch) recovers() {
	m.t.Helper()
	game, err := m.recovery.game(m.t.Context())
	if err != nil {
		m.t.Fatal(err)
	}
	got, err := game.Hash()
	if err != nil {
		m.t.Fatal(err)
	}
	if want := straightHash(m.t, m.commands, int64(game.Tick())); game.Tick() != m.game.Tick() || !bytes.Equal(got[:], want[:]) {
		m.t.Errorf("the match at tick %d is not the one that was played up to tick %d", game.Tick(), m.game.Tick())
	}
	m.game = game
}

// This is the check of task P7-11: a match goes on after a crash as if no command had ever been removed, also from an older
// snapshot, and gives no number of a command twice. Once no snapshot is left, it does not start as another match.
func TestRecoveryAfterPruning(t *testing.T) {
	t.Parallel()
	m := newLongMatch(t)
	m.play(6)
	m.exec("UPDATE match_snapshots SET created_at = now() - interval '100 days' + tick * interval '1 day'") // One for each day.
	m.play(14)
	m.exec("UPDATE match_commands SET received_at = now() - interval '91 days'")
	// The newest 12 snapshots are those after the commands 9 to 20.
	m.prune(9)
	m.prune(0)
	if left, err := m.store.CommandsAfter(t.Context(), m.recovery.lease.Match, 0); err != nil || len(left) != 11 || left[0].Sequence != 10 {
		t.Fatalf("left are %+v, %v", left, err)
	}
	m.recovers()
	for broken := range 11 { // Always the newest one that still works.
		m.exec("UPDATE match_snapshots SET state = '' WHERE tick = $1", 3*(20-broken))
		m.recovers()
	}
	m.exec("UPDATE match_snapshots SET state = '' WHERE tick = 27")
	if _, err := m.recovery.game(t.Context()); !errors.Is(err, ErrNoSnapshot) {
		t.Errorf("without a snapshot that can be used: %v", err)
	}
	if x, err := m.store.SnapshotBefore(t.Context(), m.recovery.lease.Match, 27); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a snapshot at tick %d is left, %v", x.Tick, err)
	}
}

// Even if every command is gone, the next one gets a number that none ever had.
func TestSequencesRiseAfterPruning(t *testing.T) {
	t.Parallel()
	m := newLongMatch(t)
	m.play(3)
	for range 11 {
		if err := m.game.Step(); err != nil {
			t.Fatal(err)
		}
		m.save()
	}
	m.exec("UPDATE match_commands SET received_at = now() - interval '91 days'")
	m.prune(3)
	m.recovers()
	m.play(1) // It checks the number.
	newest, err := m.store.SnapshotBefore(t.Context(), m.recovery.lease.Match, math.MaxInt64)
	if err != nil || newest.LastSequence != 4 {
		t.Errorf("the newest snapshot has command %d, %v", newest.LastSequence, err)
	}
	if left, err := m.store.CommandsAfter(t.Context(), m.recovery.lease.Match, 0); err != nil || !slices.EqualFunc(left, m.commands[3:], func(a, b store.Command) bool { return a.Sequence == b.Sequence }) {
		t.Errorf("left are %+v, %v", left, err)
	}
}
