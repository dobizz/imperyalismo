package state

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// lastTick is that of the matches in these tests.
const lastTick = 60

// decodeEither reads the commands of these tests and the real ones.
func decodeEither(payload []byte) (order, error) {
	if len(payload) == 4 {
		return decodeMarch(payload)
	}
	return decode(payload)
}

// shortMatch is a match of 16 nations that ends soon and has a day and a resolution in its timeline.
func shortMatch(t *testing.T) *Match {
	t.Helper()
	m, err := build(fullMatch(), decodeEither)
	if err != nil {
		t.Fatal(err)
	}
	for seat := kernel.Seat(1); seat <= kernel.MaxSeats; seat++ {
		addUnits(t, m, nationAt(t, m, seat), "pikemen", townOf(t, m, nationAt(t, m, seat)), 1)
	}
	m.State().Archive.Note(victory.Day, scoresOf(t, m))
	m.State().Archive.Adopt(3, diplomacy.Resolution{Kind: diplomacy.CondemnResolution, Proposer: 1, Target: 2})
	return until(t, m, lastTick)
}

func shortRules(t *testing.T) match.Rules {
	set := realContent()
	return match.Rules{
		Version: "1", ContentHash: set.Hash[:],
		New: func(setup match.Setup) (match.Game, error) {
			if setup.EndTick != lastTick {
				t.Errorf("built with last tick %d", setup.EndTick)
			}
			return shortMatch(t), nil
		},
		Restore: func(snapshot []byte, endTick kernel.Tick) (match.Game, error) {
			if endTick != lastTick {
				t.Errorf("restored with last tick %d", endTick)
			}
			m, err := restore(snapshot, set, decodeEither)
			if err != nil {
				return nil, err
			}
			return m, m.EndAt(endTick)
		},
	}
}

// The moments at which a server dies while its match ends.
const (
	beforeSnapshot = "before the last snapshot"
	beforeResults  = "after the snapshot and before the results"
	afterResults   = "after the results and before the answer"
)

var errDead = errors.New("the server is dead")

// doomed is the database as a server sees it that dies at some moment: from then on nothing it does has an effect.
type doomed struct {
	*store.Store
	moment string
	dead   atomic.Bool
	// before may be nil. It runs right before the results are written.
	before func()
	// finished has the answer to the last attempt to write the results.
	finished atomic.Pointer[error]
}

func (d *doomed) dies(moment string) bool {
	if d.moment == moment {
		d.dead.Store(true)
	}
	return d.dead.Load()
}

func (d *doomed) ClaimMatches(ctx context.Context, owner string, rules store.Ruleset, lasts time.Duration, except []store.MatchID) ([]store.Lease, error) {
	if d.dead.Load() {
		return nil, errDead
	}
	return d.Store.ClaimMatches(ctx, owner, rules, lasts, except)
}

func (d *doomed) RenewLease(ctx context.Context, lease store.Lease, lasts time.Duration, tick int64) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Store.RenewLease(ctx, lease, lasts, tick)
}

func (d *doomed) ReleaseLease(ctx context.Context, lease store.Lease) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Store.ReleaseLease(ctx, lease)
}

func (d *doomed) SaveSnapshot(ctx context.Context, lease store.Lease, snapshot store.Snapshot) error {
	if snapshot.Tick == lastTick && d.dies(beforeSnapshot) {
		return errDead
	}
	return d.Store.SaveSnapshot(ctx, lease, snapshot)
}

func (d *doomed) SaveEliminations(ctx context.Context, lease store.Lease, list []store.Elimination) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Store.SaveEliminations(ctx, lease, list)
}

func (d *doomed) FinishMatch(ctx context.Context, lease store.Lease, results store.Results) error {
	if d.before != nil {
		d.before()
	}
	if d.dies(beforeResults) {
		return errDead
	}
	err := d.Store.FinishMatch(ctx, lease, results)
	d.finished.Store(&err)
	if err == nil && d.dies(afterResults) {
		return errDead
	}
	return err
}

func shortStored(t *testing.T) (*pgxpool.Pool, *store.Store, store.MatchID) {
	t.Helper()
	pool := storetest.New(t)
	s := store.New(pool)
	id := startRealMatch(t, s)
	if _, err := pool.Exec(t.Context(), "UPDATE matches SET duration_days = 7, end_tick = $1", lastTick); err != nil {
		t.Fatal(err)
	}
	return pool, s, id
}

// serveToTheEnd runs a server that gets orders in every tick, among them a resignation for the last one, until done says
// that this is enough.
func serveToTheEnd(t *testing.T, data match.Store, id store.MatchID, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	host := match.NewHost(match.HostConfig{
		Store: data, Rules: shortRules(t), Clock: fastClock{time.Now()}, SnapshotEvery: 40, LeaseTime: 10 * time.Minute, //nolint:forbidigo // As in recovery_test.go.
		Logger: slog.New(slog.DiscardHandler),
	})
	stopped := make(chan struct{})
	go func() { host.Run(ctx); close(stopped) }()
	defer func() { cancel(); wait.Receive(t, time.Minute, "the host to stop", stopped) }()
	first := uint32(firstUnit(shortMatch(t)))
	config := fullMatch()
	nations := slices.Sorted(maps.Values(config.Seats))
	deadline := time.Now().Add(30 * time.Second) //nolint:forbidigo // As above.
	ordered := kernel.Tick(-1)
	for !done() {
		if time.Now().After(deadline) { //nolint:forbidigo // As above.
			t.Fatal("the match does not end")
		}
		<-time.After(time.Millisecond) //nolint:forbidigo // As above.
		running, ok := host.Match(id)
		if !ok || running.Tick() == ordered {
			continue
		}
		ordered = running.Tick()
		seat := kernel.Seat(ordered%8 + 1)                                                                               //nolint:gosec // At most 8.
		unit := first + uint32(slices.Index(unitOrder(t, nations), config.Seats[seat]))                                  //nolint:gosec // At most 16.
		_, _ = running.Submit(ctx, seat, store.SourceBot, orderID(ordered, 1), binary.BigEndian.AppendUint32(nil, unit)) // It may be too late.
		if ordered >= lastTick-kernel.MinDelay {
			_, _ = running.Submit(ctx, 9, store.SourceWeb, orderID(ordered, 2), mustMarshal(t, resignCommand()))
		}
	}
}

// unitOrder returns the nations in the order in which shortMatch gave them units, which is that of the seats.
func unitOrder(t *testing.T, nations []string) []string {
	t.Helper()
	config, list := fullMatch(), make([]string, 0, len(nations))
	for seat := kernel.Seat(1); seat <= kernel.MaxSeats; seat++ {
		list = append(list, config.Seats[seat])
	}
	return list
}

func orderID(tick kernel.Tick, kind byte) kernel.CommandID {
	return kernel.CommandID{kind, byte(tick), byte(time.Now().UnixNano()), byte(time.Now().UnixNano() >> 8)} //nolint:gosec,forbidigo // Any will do.
}

func isFinished(t *testing.T, s *store.Store, id store.MatchID) bool {
	t.Helper()
	m, err := s.Match(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return m.Status == store.StatusFinished
}

func countOf(t *testing.T, pool *pgxpool.Pool, table string) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// wantStraightResults checks that the stored results are those of a match with the same commands that no server ever left.
func wantStraightResults(t *testing.T, pool *pgxpool.Pool, s *store.Store, id store.MatchID) {
	t.Helper()
	newest, err := s.SnapshotBefore(t.Context(), id, math.MaxInt64)
	if err != nil {
		t.Fatal(err)
	}
	straight := shortMatch(t)
	commands, err := s.CommandsAfter(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	late := 0
	for _, c := range commands {
		// The write of a command can take until its tick is over. Then it gets a later tick, but not if the match ends
		// first: the log has it, and it never ran.
		if c.Sequence > newest.LastSequence {
			if c.Tick <= lastTick {
				late++
			}
			continue
		}
		if err := straight.Enqueue(kernel.Command{
			Tick: kernel.Tick(c.Tick), Sequence: kernel.Sequence(c.Sequence), Seat: kernel.Seat(c.Seat), //nolint:gosec // At most 16.
			ID: kernel.CommandID(c.ID), Payload: c.Payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	steps(t, straight, lastTick)
	end, over := straight.Over()
	told := resultsOf(t, straight)
	got, err := s.Results(t.Context(), id)
	if err != nil || !over {
		t.Fatalf("Results() = %v, over: %t", err, over)
	}
	if got.Tick != lastTick || got.EndedBy != store.EndedByTime || got.Winner != int(end.Winner) || got.Winner == 0 {
		t.Errorf("ended at %d by %s with winner %d, want %+v", got.Tick, got.EndedBy, got.Winner, end)
	}
	if len(got.Ranking) != len(told.Ranking) || len(got.Ranking) != kernel.MaxSeats || countOf(t, pool, "match_results") != kernel.MaxSeats {
		t.Fatalf("%d places, want %d", len(got.Ranking), len(told.Ranking))
	}
	for i, x := range told.Ranking {
		if want := (store.Rank{
			Seat: int(x.Seat), Rank: x.Rank, Economy: int(x.Economy), Diplomacy: int(x.Diplomacy), Military: int(x.Military),
		}); got.Ranking[i] != want {
			t.Errorf("place %d: %+v, want %+v", i, got.Ranking[i], want)
		}
	}
	if len(got.Days) != kernel.MaxSeats || len(got.Events) != 1 || got.Events[0].Kind != store.EventCondemnation {
		t.Errorf("a timeline of %d totals and %+v", len(got.Days), got.Events)
	}
	fall, lost := straight.Fall(9)
	if lost != (len(got.Losers) == 1) || lost && got.Losers[0] != (store.Elimination{Seat: 9, Tick: int64(fall.Tick), Route: store.EliminationResigned}) {
		t.Errorf("losers %+v, want %+v", got.Losers, fall)
	}
	if want := hash(t, straight); newest.Tick != lastTick || !slices.Equal(newest.Hash, want[:]) {
		t.Errorf("the last snapshot, of tick %d, is not that of the straight match", newest.Tick)
	}
	t.Logf("%d commands, %d too late, a loser: %t", len(commands), late, lost)
}

// expireLeases spares the test the wait for the lease of a dead server to run out.
func expireLeases(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "UPDATE match_leases SET expires_at = now()"); err != nil {
		t.Fatal(err)
	}
}

// This is the check of task P7-10: whenever a server dies while its match ends, the results are written once, and they are
// those of a match that nothing disturbed.
func TestResultsAreWrittenExactlyOnce(t *testing.T) {
	t.Parallel()
	for name, moments := range map[string][]string{
		"never":        nil,
		beforeSnapshot: {beforeSnapshot},
		beforeResults:  {beforeResults},
		afterResults:   {afterResults},
		"again and again": {
			beforeSnapshot, beforeResults, beforeSnapshot, beforeResults, afterResults,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, s, id := shortStored(t)
			for _, moment := range moments {
				server := &doomed{Store: s, moment: moment}
				serveToTheEnd(t, server, id, server.dead.Load)
				if wrote := moment == afterResults; isFinished(t, s, id) != wrote || (countOf(t, pool, "match_results") > 0) != wrote {
					t.Fatalf("died %s, and the match is finished: %t", moment, !wrote)
				}
				expireLeases(t, pool)
			}
			serveToTheEnd(t, s, id, func() bool { return isFinished(t, s, id) })
			wantStraightResults(t, pool, s, id)
			var tokens int
			if err := pool.QueryRow(t.Context(), "SELECT fencing_token FROM match_leases").Scan(&tokens); err != nil {
				t.Fatal(err)
			}
			// Nobody takes a match again that has its results.
			if want := max(1, len(moments)+1); name != afterResults && name != "again and again" && tokens != want {
				t.Errorf("the match had %d owners, want %d", tokens, want)
			}
			rules := shortRules(t)
			if again, err := s.ClaimMatches(t.Context(), "another", store.Ruleset{Version: rules.Version, ContentHash: rules.ContentHash}, time.Minute, nil); err != nil || len(again) != 0 {
				t.Errorf("claimed %+v, %v", again, err)
			}
		})
	}
}

// A server that is held up right before it writes the results finds that another one has written them, and changes nothing.
func TestOldOwnerWritesNoResults(t *testing.T) {
	t.Parallel()
	pool, s, id := shortStored(t)
	old := &doomed{Store: s}
	var before store.Results
	old.before = func() {
		expireLeases(t, pool)
		serveToTheEnd(t, s, id, func() bool { return isFinished(t, s, id) })
		var err error
		if before, err = s.Results(t.Context(), id); err != nil {
			t.Error(err)
		}
	}
	serveToTheEnd(t, old, id, func() bool { return old.finished.Load() != nil })
	if err := *old.finished.Load(); !errors.Is(err, store.ErrLeaseLost) {
		t.Errorf("the old owner wrote results: %v", err)
	}
	after, err := s.Results(t.Context(), id)
	if err != nil || !slices.Equal(after.Ranking, before.Ranking) || len(after.Ranking) != kernel.MaxSeats {
		t.Errorf("results %+v, before %+v, %v", after, before, err)
	}
	wantStraightResults(t, pool, s, id)
}
