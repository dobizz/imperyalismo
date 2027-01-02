package match

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const matchID = store.MatchID("match-1")

// memory is a store that lives as long as the test. Unlike the real one it can fail.
type memory struct {
	mu sync.Mutex
	fakeLog
	match     store.MatchToRun
	snapshots map[int64]store.Snapshot
	hashes    map[int64]store.StateHash
	token     int64
	// results are those that were stored, of which there must never be more than one.
	results []store.Results
	held    bool
	// waiting are the matches that are suspended, and asked the rules of the last claim.
	waiting []store.SuspendedMatch
	asked   store.Ruleset
	// pauses are those that were stored.
	pauses []store.Pause
	// prunable is what each call of PruneCommands removes, and prunings how many calls there were.
	prunable []int
	prunings int
	// expired are the matches that ended long ago, with what each call of ClearMatch removes, and clearings the calls.
	expired map[store.MatchID][]store.Cleared
	// oldCalls has how many entries of the log of agents each call of PruneAgentCalls removes.
	oldCalls  []int
	clearings []store.MatchID
	// visits holds the last visits, by seat.
	visits map[int]int64
	// fail returns an error for an operation that must not work.
	fail func(operation string) error
}

func newMemory() *memory {
	return &memory{
		match: store.MatchToRun{
			Match: store.Match{ID: matchID, Status: store.StatusStarting, DurationDays: 7, Seats: []store.Seat{
				{No: 1, User: "alice", Controller: store.ControllerHuman, Nation: "nation_a"},
				{No: 2, Controller: store.ControllerBot, BotLevel: "easy", Nation: "nation_b"},
			}},
			RulesetVersion: "1", ContentHash: []byte{1}, Seed: []byte("sixteen byte seed"), EndTick: 3_024_000,
		},
		snapshots: map[int64]store.Snapshot{}, hashes: map[int64]store.StateHash{},
	}
}

// begin locks the store for an operation.
func (s *memory) begin(operation string) (end func(), err error) {
	s.mu.Lock()
	if s.fail != nil {
		err = s.fail(operation)
	}
	return s.mu.Unlock, err
}

// set changes the store while a host uses it.
func (s *memory) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *memory) ClaimMatches(_ context.Context, owner string, rules store.Ruleset, lasts time.Duration, except []store.MatchID) ([]store.Lease, error) {
	end, err := s.begin("claim")
	defer end()
	s.asked = rules // Unlike the real store it hands over a match of other rules too, which the host must then give back.
	if err != nil || s.held || s.match.Status == store.StatusFinished || s.match.Status == store.StatusPaused || len(except) > 0 || owner == "" || lasts != leaseTime {
		return nil, err
	}
	s.held = true
	s.token++
	return []store.Lease{{Match: matchID, Token: s.token}}, nil
}

func (s *memory) MarkUnfit(context.Context, store.Ruleset) error {
	end, err := s.begin("mark")
	defer end()
	return err
}

func (s *memory) SuspendedMatches(context.Context) ([]store.SuspendedMatch, error) {
	end, err := s.begin("suspended")
	defer end()
	return slices.Clone(s.waiting), err
}

// write is begin for an operation that needs the lease.
func (s *memory) write(operation string, lease store.Lease) (end func(), err error) {
	end, err = s.begin(operation)
	if err == nil && lease != (store.Lease{Match: matchID, Token: s.token}) {
		err = store.ErrLeaseLost
	}
	return end, err
}

func (s *memory) RenewLease(_ context.Context, lease store.Lease, _ time.Duration, tick int64) error {
	end, err := s.write("renew", lease)
	defer end()
	if err == nil {
		s.match.CurrentTick = max(s.match.CurrentTick, tick)
	}
	return err
}

func (s *memory) ReleaseLease(_ context.Context, lease store.Lease) error {
	end, err := s.write("release", lease)
	defer end()
	if err == nil {
		s.held = false
	}
	return err
}

func (s *memory) Match(context.Context, store.MatchID) (store.Match, error) {
	end, err := s.begin("seats")
	defer end()
	return s.match.Match, err
}

func (s *memory) LastVisits(context.Context, store.MatchID) (map[int]int64, error) {
	end, err := s.begin("visits")
	defer end()
	return maps.Clone(s.visits), err
}

func (s *memory) LastAgentCommands(context.Context, store.MatchID) (map[int]int64, error) {
	end, err := s.begin("orders")
	defer end()
	ticks := map[int]int64{}
	for _, c := range s.stored {
		if c.Source == store.SourceMCP {
			ticks[c.Seat] = max(ticks[c.Seat], c.Tick)
		}
	}
	return ticks, err
}

func (s *memory) MatchToRun(context.Context, store.MatchID) (store.MatchToRun, error) {
	end, err := s.begin("setup")
	defer end()
	return s.match, err
}

func (s *memory) SnapshotBefore(_ context.Context, _ store.MatchID, tick int64) (store.Snapshot, error) {
	end, err := s.begin("snapshot")
	defer end()
	for _, at := range slices.Backward(slices.Sorted(maps.Keys(s.snapshots))) {
		if at < tick {
			return s.snapshots[at], err
		}
	}
	return store.Snapshot{}, errors.Join(err, store.ErrNotFound)
}

func (s *memory) CommandsAfter(_ context.Context, _ store.MatchID, sequence int64) (after []store.Command, err error) {
	end, err := s.begin("commands")
	defer end()
	for _, c := range s.stored {
		if c.Sequence > sequence {
			after = append(after, c)
		}
	}
	return after, err
}

func (s *memory) BeginMatch(_ context.Context, lease store.Lease, first store.Snapshot) error {
	end, err := s.write("begin", lease)
	defer end()
	if err == nil {
		s.match.Status = store.StatusRunning
		s.snapshots[first.Tick] = first
	}
	return err
}

func (s *memory) SaveSnapshot(_ context.Context, lease store.Lease, snapshot store.Snapshot) error {
	end, err := s.write("save", lease)
	defer end()
	if err == nil {
		s.snapshots[snapshot.Tick] = snapshot
		s.match.CurrentTick = max(s.match.CurrentTick, snapshot.Tick)
	}
	return err
}

func (s *memory) SaveStateHashes(_ context.Context, lease store.Lease, hashes []store.StateHash) (differ []int64, err error) {
	end, err := s.write("hash", lease)
	defer end()
	if err != nil {
		return nil, err
	}
	for _, h := range hashes {
		if old, ok := s.hashes[h.Tick]; !ok {
			s.hashes[h.Tick] = h
		} else if !bytes.Equal(old.Hash, h.Hash) {
			differ = append(differ, h.Tick)
		}
		s.match.CurrentTick = max(s.match.CurrentTick, h.Tick)
	}
	return differ, nil
}

func (s *memory) StateHashesAfter(_ context.Context, _ store.MatchID, tick int64) (after []store.StateHash, err error) {
	end, err := s.begin("hashes")
	defer end()
	for _, at := range slices.Sorted(maps.Keys(s.hashes)) {
		if at > tick {
			after = append(after, s.hashes[at])
		}
	}
	return after, err
}

func (s *memory) SaveEliminations(_ context.Context, lease store.Lease, list []store.Elimination) error {
	end, err := s.write("losers", lease)
	defer end()
	if err == nil {
		s.eliminate(list)
	}
	return err
}

func (s *memory) eliminate(list []store.Elimination) {
	seats := slices.Clone(s.match.Seats)
	for _, e := range list {
		if seat := &seats[e.Seat-1]; seat.Elimination == "" {
			seat.Elimination, seat.EliminatedTick = e.Route, e.Tick
		}
	}
	s.match.Seats = seats
}

func (s *memory) FinishMatch(_ context.Context, lease store.Lease, r store.Results) error {
	end, err := s.write("finish", lease)
	defer end()
	if err == nil && s.match.Status == store.StatusRunning {
		s.match.Status, s.match.WinnerSeat, s.match.CurrentTick = store.StatusFinished, r.Winner, r.Tick
		s.eliminate(r.Losers)
		s.results = append(s.results, r)
	}
	return err
}

func (s *memory) PauseMatch(_ context.Context, lease store.Lease, pause store.Pause) error {
	end, err := s.write("pause", lease)
	defer end()
	if err == nil && s.match.Status == store.StatusRunning {
		s.match.Status, s.match.CurrentTick = store.StatusPaused, max(s.match.CurrentTick, pause.Tick-1)
		s.pauses = append(s.pauses, pause)
	}
	return err
}

func (s *memory) SaveCommands(ctx context.Context, lease store.Lease, commands []store.Command) ([]int64, error) {
	end, err := s.write("log", lease)
	defer end()
	if err != nil {
		return nil, err
	}
	return s.fakeLog.SaveCommands(ctx, commands)
}

// PruneCommands removes one of the pieces that the test put there.
func (s *memory) PruneCommands(_ context.Context, lease store.Lease) (int, error) {
	end, err := s.write("prune", lease)
	defer end()
	s.prunings++
	if err != nil || len(s.prunable) == 0 {
		return 0, err
	}
	removed := s.prunable[0]
	s.prunable = s.prunable[1:]
	return removed, nil
}

func (s *memory) ExpiredMatches(context.Context) ([]store.MatchID, error) {
	end, err := s.begin("expired")
	defer end()
	return slices.Sorted(maps.Keys(s.expired)), err
}

// ClearMatch removes one of the pieces that the test put there. An operation has the name of its match.
func (s *memory) ClearMatch(_ context.Context, id store.MatchID) (store.Cleared, error) {
	end, err := s.begin("clear " + string(id))
	defer end()
	s.clearings = append(s.clearings, id)
	if err != nil || len(s.expired[id]) == 0 {
		return store.Cleared{}, err
	}
	removed := s.expired[id][0]
	s.expired[id] = s.expired[id][1:]
	return removed, nil
}

// PruneAgentCalls removes one of the numbers that the test put there.
func (s *memory) PruneAgentCalls(context.Context) (int, error) {
	end, err := s.begin("prune calls")
	defer end()
	if err != nil || len(s.oldCalls) == 0 {
		return 0, err
	}
	removed := s.oldCalls[0]
	s.oldCalls = s.oldCalls[1:]
	return removed, nil
}

// testGame is a small match with a snapshot format.
type testGame struct {
	*kernel.Loop[testWorld]
	*kernel.Queue[testWorld, string]
	plot
}

// plot says when the nations of a test game lose. Both numbers are 0 if they do not.
type plot struct {
	// second is when seat 2 resigns, and first when seat 1 loses its land. If seat 2 loses, and then nobody else, seat 1
	// goes on alone unless it wins.
	second, first kernel.Tick
	// wins says that the match is over once seat 2 has lost.
	wins bool
	// timed is when seat 1 wins because the time is up, or 0.
	timed kernel.Tick
	// broken makes it impossible to work out the results.
	broken bool
	// audit says what does not add up after a tick, and step what goes wrong in one. Both may be nil.
	audit func(kernel.Tick) []economy.Discrepancy
	step  func(kernel.Tick) error
	sales []trade.SeatSale
}

func (g testGame) Audit() []economy.Discrepancy {
	if g.audit == nil {
		return nil
	}
	return g.audit(g.Tick())
}

func (g testGame) Sales() []trade.SeatSale { return g.sales }

func (g testGame) Step() error {
	if g.step != nil {
		if err := g.step(g.Tick() + 1); err != nil {
			return err
		}
	}
	return g.Loop.Step()
}

func (g testGame) Fall(seat kernel.Seat) (victory.Fall, bool) {
	at, route := g.first, victory.Military
	if seat == 2 {
		at, route = g.second, victory.Resigned
	}
	if seat > 2 || at == 0 || g.Tick() < at {
		return victory.Fall{}, false
	}
	return victory.Fall{Nation: world.NationID(seat), Route: route, Tick: at}, true
}

func (g testGame) Over() (victory.End, bool) {
	switch {
	case g.timed != 0 && g.Tick() >= g.timed:
		return victory.End{Tick: g.timed, Winner: 1, Nation: "nation_a", TimeUp: true}, true
	case g.wins && g.Tick() >= g.second:
		return victory.End{Tick: g.second, Winner: 1, Nation: "nation_a"}, true
	case g.first != 0 && g.Tick() >= max(g.first, g.second):
		return victory.End{Tick: max(g.first, g.second)}, true
	}
	return victory.End{}, false
}

func (g testGame) Results() (victory.Results, error) {
	if g.broken {
		return victory.Results{}, errNoResults
	}
	return victory.Results{
		Ranking: []victory.Result{{Seat: 1, Rank: 1, Economy: int64(g.Tick()), Diplomacy: 2, Military: 3}, {Seat: 2, Rank: 2}},
		Events: []victory.Event{
			{Tick: 1, Kind: victory.Annexation, Seat: 2, Other: 1},
			{Tick: 2, Kind: victory.Embargo, Seat: 1, Other: 2},
			{Tick: 3, Kind: victory.Claim, Seat: 1, Other: 2, Province: "sussex"},
			{Tick: 4, Kind: victory.Condemnation, Seat: 2, Other: 1},
		},
		Days: []victory.DayTotal{{Tick: 10, Seat: 1, Total: 700}},
	}, nil
}

var errNoResults = errors.New("no results")

func (p plot) rules(t *testing.T) Rules {
	rules := testGames(t)
	begin, restore := rules.New, rules.Restore
	with := func(g Game, err error) (Game, error) {
		if err != nil {
			return nil, err
		}
		game, ok := g.(testGame)
		if !ok {
			t.Fatal("another game")
		}
		game.plot = p
		return game, nil
	}
	rules.New = func(s Setup) (Game, error) { return with(begin(s)) }
	rules.Restore = func(data []byte, end kernel.Tick) (Game, error) { return with(restore(data, end)) }
	return rules
}

func (g testGame) Hash() (kernel.Hash, error) { return kernel.HashState(g.Loop) }

func (g testGame) Capture() (func() ([]byte, error), error) { return world.CaptureSnapshot(g.Loop) }

func (g testGame) Feed(seat kernel.Seat) (*vision.Feed, bool) { return testFeed(g.Loop, seat) }

func (g testGame) Journal(kernel.Seat) ([]vision.Entry, bool) { return nil, true }

func (g testGame) Cedes(kernel.Seat, []byte) (gives, unsure bool) { return false, false }

func (g testGame) Try(kernel.Seat, []byte) (func() (kernel.Result, error), bool, error) {
	return func() (kernel.Result, error) { return kernel.Accepted, nil }, true, nil
}

func (g testGame) PreviewOrders(seat kernel.Seat, request *pb.PreviewOrders) (func() (*pb.OrdersPreview, error), bool, error) {
	tick := uint32(g.Tick()) //nolint:gosec // A test is short.
	return func() (*pb.OrdersPreview, error) {
		return &pb.OrdersPreview{Nonce: request.GetNonce(), Tick: tick}, nil
	}, seat <= 2, nil
}

func testGames(t *testing.T) Rules {
	return Rules{
		Version: "1", ContentHash: []byte{1},
		New: func(setup Setup) (Game, error) {
			if want := map[kernel.Seat]string{1: "nation_a", 2: "nation_b"}; !maps.Equal(setup.Seats, want) {
				t.Errorf("seats = %v, want %v", setup.Seats, want)
			}
			if setup.Days != 7 || setup.EndTick != 3_024_000 || string(setup.Seed) != "sixteen byte seed" {
				t.Errorf("%d days up to tick %d with seed %q, want those of the match", setup.Days, setup.EndTick, setup.Seed)
			}
			queue, loop := newLoop(t)
			return testGame{Loop: loop, Queue: queue}, nil
		},
		Restore: func(snapshot []byte, end kernel.Tick) (Game, error) {
			if end != 3_024_000 {
				t.Errorf("restored a match that ends at %d", end)
			}
			queue, err := kernel.NewQueue(testRules())
			if err != nil {
				return nil, err
			}
			loop, err := world.DecodeSnapshot(snapshot, world.Blank(worldtest.Content()), queue.System())
			return testGame{Loop: loop, Queue: queue}, err
		},
	}
}

// server is a host that runs until stop.
type server struct {
	*Host
	clock *fakeClock
	logs  bytes.Buffer
	stop  func()
}

func startServer(t *testing.T, s *memory, change func(*HostConfig)) *server {
	t.Helper()
	v := &server{clock: newClock()}
	config := HostConfig{Store: s, Rules: testGames(t), Clock: v.clock, Logger: slog.New(slog.NewTextHandler(&v.logs, nil))}
	if change != nil {
		change(&config)
	}
	v.Host = NewHost(config)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { v.Run(ctx); close(done) }()
	v.stop = func() {
		cancel()
		wait.Receive(t, time.Minute, "the host to stop", done)
	}
	synctest.Wait()
	return v
}

// ticks lets some ticks pass, one by one.
func (v *server) ticks(n int) {
	for range n {
		v.clock.advance(TickLength)
	}
	synctest.Wait()
}

func (v *server) running(t *testing.T) *Running {
	t.Helper()
	m, ok := v.Match(matchID)
	if !ok {
		t.Fatalf("the match does not run:\n%s", &v.logs)
	}
	return m
}

func (v *server) order(t *testing.T, id byte, payload string) kernel.Receipt {
	t.Helper()
	receipt, err := v.running(t).Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{id}, []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func (v *server) wantLog(t *testing.T, want string) {
	t.Helper()
	if !strings.Contains(v.logs.String(), want) {
		t.Errorf("no %q in the log:\n%s", want, &v.logs)
	}
}

// straightHash is the hash that the log gives after the given ticks without any interruption.
func straightHash(t *testing.T, commands []store.Command, ticks int64) kernel.Hash {
	t.Helper()
	queue, loop := newLoop(t)
	for _, c := range commands {
		if err := queue.Enqueue(kernel.Command{
			Tick: kernel.Tick(c.Tick), Sequence: kernel.Sequence(c.Sequence), Seat: kernel.Seat(c.Seat), //nolint:gosec // Small.
			ID: kernel.CommandID(c.ID), Payload: c.Payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for range ticks {
		if err := loop.Step(); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := kernel.HashState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func (s *memory) newest() (tick int64) {
	for at := range s.snapshots {
		tick = max(tick, at)
	}
	return tick
}

func (s *memory) wantStraight(t *testing.T) {
	t.Helper()
	newest := s.snapshots[s.newest()]
	if want := straightHash(t, s.stored, newest.Tick); !bytes.Equal(newest.Hash, want[:]) {
		t.Errorf("the state at tick %d is not that of an uninterrupted match", newest.Tick)
	}
}

func TestHostRunsAndResumesAMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, func(c *HostConfig) { c.SnapshotEvery = 40 })
		if s.match.Status != store.StatusRunning || len(s.snapshots) != 1 {
			t.Fatalf("status %s, %d snapshots", s.match.Status, len(s.snapshots))
		}
		if got := v.Matches(); len(got) != 1 || got[matchID] != v.running(t) {
			t.Errorf("Matches() = %v", got)
		}
		v.ticks(50)
		first := v.order(t, 1, "ok")
		v.ticks(60)
		if got := slices.Sorted(maps.Keys(s.snapshots)); !slices.Equal(got, []int64{0, 40, 80}) {
			t.Errorf("snapshots at %v", got)
		}
		v.order(t, 2, "ok") // Still waits for its tick when the server stops.
		v.stop()
		if _, ok := v.Match(matchID); ok || s.newest() != 110 {
			t.Errorf("still runs: %v; newest snapshot at %d", ok, s.newest())
		}
		s.wantStraight(t)

		v = startServer(t, s, nil)
		v.ticks(10)
		if got := v.order(t, 1, "ok"); got.Result != kernel.Accepted || first.Tick != 52 {
			t.Errorf("after the restart a repeat got %+v, the first %+v", got, first)
		}
		if got := v.order(t, 2, "ok"); got.Result != kernel.Accepted {
			t.Errorf("the command that waited got %+v", got)
		}
		if got := v.order(t, 3, "ok"); got.Sequence != 3 || got.Tick != 122 {
			t.Errorf("a new command got %+v", got)
		}
		v.stop()
		s.wantStraight(t)
	})
}

// crash returns what the store holds after a server died at tick 100, with snapshots at 0, 40 and 80
// and commands at ticks 12, 52 and 92.
func crash(t *testing.T) *memory {
	t.Helper()
	return crashWithHashes(t, 0) // The first would come at tick 300.
}

// crashWithHashes is crash for a match that records a hash more often than usual.
func crashWithHashes(t *testing.T, every kernel.Tick) *memory {
	t.Helper()
	s := newMemory()
	v := startServer(t, s, func(c *HostConfig) { c.SnapshotEvery, c.HashEvery = 40, every })
	for id := range byte(3) {
		v.ticks(10 + 30*int(min(id, 1)))
		v.order(t, id, "ok")
	}
	v.ticks(100 - 90)
	s.set(func() { s.fail = func(string) error { return errDatabase } }) // The last snapshot does not get through.
	v.stop()
	v.wantLog(t, "snapshot not saved")
	s.fail, s.held = nil, false // The lease runs out.
	s.match.CurrentTick = 80    // Whether the last renewal saw the last tick depends on the scheduler.
	for tick := range s.hashes {
		s.match.CurrentTick = max(s.match.CurrentTick, tick)
	}
	return s
}

func TestRecoveryAfterACrash(t *testing.T) {
	for name, tt := range map[string]struct {
		change   func(*memory)
		wantTick int64
		wantLog  string
	}{
		"newest snapshot": {func(*memory) {}, 92, "snapshot_tick=80 tick=92"},
		"damaged state": {func(s *memory) {
			snapshot := s.snapshots[80]
			snapshot.State = snapshot.State[:100]
			s.snapshots[80] = snapshot
		}, 92, "snapshot_tick=40 tick=92"},
		"wrong hash": {func(s *memory) {
			snapshot := s.snapshots[80]
			snapshot.Hash = []byte{1}
			s.snapshots[80] = snapshot
		}, 92, "snapshot_tick=40 tick=92"},
		"snapshot of other rules": {func(s *memory) {
			snapshot := s.snapshots[80]
			snapshot.RulesetVersion = "0"
			s.snapshots[80] = snapshot
		}, 92, "snapshot_tick=40 tick=92"},
		"no commands after the last tick": {func(s *memory) { s.match.CurrentTick = 97 }, 97, "tick=97"},
		// The server had stored the command, but was too late and died before it could move it.
		"late command": {func(s *memory) { s.stored[2].Tick = 79 }, 82, "tick=82"},
	} {
		synctest.Test(t, func(t *testing.T) {
			s := crash(t)
			tt.change(s)
			v := startServer(t, s, nil)
			v.running(t)
			v.stop()
			if s.newest() != tt.wantTick {
				t.Errorf("%s: resumed at tick %d, want %d", name, s.newest(), tt.wantTick)
			}
			v.wantLog(t, tt.wantLog)
			s.wantStraight(t)
		})
	}
}

func TestMatchesThatCannotRun(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*memory, *HostConfig)
		want   string
	}{
		"other rules":   {func(_ *memory, c *HostConfig) { c.Rules.Version = "2" }, ErrOtherRules.Error()},
		"other content": {func(_ *memory, c *HostConfig) { c.Rules.ContentHash = []byte{2} }, ErrOtherRules.Error()},
		"no snapshot":   {func(s *memory, _ *HostConfig) { clear(s.snapshots) }, ErrNoSnapshot.Error()},
		"only damaged snapshots": {func(_ *memory, c *HostConfig) {
			c.Rules.Restore = func([]byte, kernel.Tick) (Game, error) { panic("bug in a decoder") }
		}, ErrNoSnapshot.Error()},
		"commands out of order": {func(s *memory, _ *HostConfig) {
			delete(s.snapshots, 80)
			delete(s.snapshots, 40)
			slices.Reverse(s.stored)
		}, "replay"},
		"failing simulation": {func(s *memory, _ *HostConfig) { s.stored[2].Payload = []byte("fail") }, errBroken.Error()},
		"cannot be built": {func(s *memory, c *HostConfig) {
			s.match.Status = store.StatusStarting
			c.Rules.New = func(Setup) (Game, error) { return nil, errBroken }
		}, errBroken.Error()},
	} {
		synctest.Test(t, func(t *testing.T) {
			s := crash(t)
			attempts := 0
			s.fail = func(operation string) error {
				if operation == "setup" {
					attempts++
				}
				return nil
			}
			v := startServer(t, s, func(c *HostConfig) { tt.change(s, c) })
			v.ticks(50)
			if _, ok := v.Match(matchID); ok || attempts != 1 {
				t.Errorf("%s: runs: %v, after %d attempts", name, ok, attempts)
			}
			v.wantLog(t, tt.want)
			if s.held {
				t.Errorf("%s: the host keeps the lease", name)
			}
			v.stop()
			if s.newest() > 80 {
				t.Errorf("%s: a snapshot was written at tick %d", name, s.newest())
			}
		})
	}
}

func TestHostTriesAgainWhenTheDatabaseIsBack(t *testing.T) {
	for _, operation := range []string{"claim", "setup", "snapshot", "commands", "seats", "log", "begin"} {
		synctest.Test(t, func(t *testing.T) {
			s := crash(t)
			s.stored[2].Tick = 79 // Needs the log.
			if operation == "begin" {
				s.match.Status = store.StatusStarting
			}
			s.fail = func(o string) error {
				if o == operation {
					return errDatabase
				}
				return nil
			}
			v := startServer(t, s, nil)
			v.ticks(20)
			if _, ok := v.Match(matchID); ok {
				t.Errorf("%s: runs without it", operation)
			}
			s.set(func() { s.fail = nil })
			v.ticks(6)
			v.running(t)
			v.stop()
		})
	}
	synctest.Test(t, func(t *testing.T) { // The log answers, but refuses the late command.
		s := crash(t)
		s.stored[2].Tick = 79
		s.refuses = func(store.Command) bool { return true }
		v := startServer(t, s, nil)
		v.wantLog(t, "0 of 1 late commands")
		v.stop()
	})
}

func TestFailedMatchIsLeftAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		v.ticks(5)
		v.order(t, 1, "fail")
		v.ticks(50)
		if _, ok := v.Match(matchID); ok || s.newest() != 0 {
			t.Errorf("runs: %v; a broken state was saved: %v", ok, s.newest() != 0)
		}
		v.wantLog(t, "match does not run")
		v.stop()
	})
}

func TestSeatsFollowTheDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		if got := v.running(t).Seats(); len(got) != 2 || got[0].User != "alice" {
			t.Errorf("seats = %+v", got)
		}
		s.set(func() { // As store.DeleteUser does it.
			s.match.Seats = slices.Clone(s.match.Seats)
			s.match.Seats[0].User, s.match.Seats[0].Controller, s.match.Seats[0].BotLevel = "", store.ControllerBot, "medium"
		})
		v.ticks(int(leaseTime / renewalsPerLease / TickLength))
		if got := v.running(t).Seats(); got[0].Controller != store.ControllerBot || got[0].Nation != "nation_a" {
			t.Errorf("seats = %+v", got)
		}
		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "seats" {
					return errDatabase
				}
				return nil
			}
		})
		v.ticks(int(leaseTime / renewalsPerLease / TickLength))
		v.wantLog(t, "seats not read")
		v.running(t) // It goes on with what it knows.
		s.set(func() { s.fail = nil })
		v.stop()
	})
}

// The lobby says when a seat has passed on, and then nobody has to wait for the next renewal.
func TestSeatsChangeAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		swap := func(user store.UserID, controller, level string) {
			s.set(func() {
				s.match.Seats = slices.Clone(s.match.Seats)
				s.match.Seats[1].User, s.match.Seats[1].Controller, s.match.Seats[1].BotLevel = user, controller, level
			})
		}
		swap("dora", store.ControllerHuman, "")
		if got := v.running(t).Seats()[1]; got.User != "" {
			t.Errorf("seat %+v before anybody was told", got)
		}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		v.SeatsChanged(gone, matchID) // The player who asked has closed the page.
		if got := v.running(t).Seats()[1]; got.User != "dora" || got.Controller != store.ControllerHuman {
			t.Errorf("seat %+v", got)
		}
		v.SeatsChanged(t.Context(), "another match")

		// The match may have the answer of the database that is older for a moment, but not for longer.
		var both sync.WaitGroup
		swap("", store.ControllerBot, "medium")
		for range 10 {
			both.Go(func() { v.SeatsChanged(t.Context(), matchID) })
		}
		wait.Done(t, time.Minute, "the seats to be read", both.Wait)
		if got := v.running(t).Seats()[1]; got.Controller != store.ControllerBot {
			t.Errorf("seat %+v", got)
		}
		s.set(func() { s.fail = func(string) error { return errDatabase } })
		v.SeatsChanged(t.Context(), matchID)
		v.wantLog(t, "seats not read")
		s.set(func() { s.fail = nil })
		v.stop()
		// Whoever recovers the match takes the seats of the database.
		swap("eve", store.ControllerHuman, "")
		v = startServer(t, s, nil)
		if got := v.running(t).Seats()[1]; got.User != "eve" {
			t.Errorf("seat %+v after a restart", got)
		}
		v.stop()
	})
}

// The player of a tutorial has ended it, which only the database knows. Another match in that state goes on: its results are still to come.
func TestAnEndedTutorialStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		running := v.running(t)
		s.set(func() { s.match.Status = store.StatusFinished })
		v.SeatsChanged(t.Context(), matchID)
		synctest.Wait()
		v.running(t)
		s.set(func() { s.match.Tutorial = true })
		v.ticks(int(leaseTime / renewalsPerLease / TickLength)) // Nobody told this server.
		synctest.Wait()
		if _, ok := v.Match(matchID); ok || running.Err() != nil {
			t.Errorf("runs: %t, error: %v", ok, running.Err())
		}
		if len(s.results) != 0 {
			t.Errorf("results: %+v", s.results)
		}
		v.stop()
	})
}

func TestSnapshotFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		v.ticks(1450)
		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "save" {
					return errDatabase
				}
				return nil
			}
		})
		v.ticks(100)
		v.wantLog(t, "snapshot not saved")
		s.set(func() { s.fail = nil })
		v.ticks(110) // It does not wait for another 5 minutes.
		if got := s.newest(); got != 1650 {
			t.Errorf("newest snapshot at %d", got)
		}
		v.stop()
	})
}

func TestSlowSnapshots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := 0
		release := make(chan struct{})
		g := newGame(t, func(c *Config) {
			c.SnapshotEvery = 2
			c.Capture = func() (func(context.Context) error, error) {
				started++
				return func(context.Context) error { held(release); return nil }, nil
			}
		})
		for range 7 {
			g.clock.advance(TickLength)
		}
		g.wantTick(t, 7) // The match goes on, but takes no second snapshot in the meantime.
		if started != 1 {
			t.Errorf("%d snapshots at a time", started)
		}
		g.cancel()
		synctest.Wait()
		select {
		case <-g.Done():
			t.Error("the match ended during a snapshot")
		default:
		}
		close(release)
		g.stop(t)
		if started != 2 {
			t.Errorf("%d snapshots, want one more at the end", started)
		}
	})
}

func TestFailedCaptureStopsTheMatch(t *testing.T) {
	for _, every := range []kernel.Tick{1, 100} { // During the match, and at its end.
		synctest.Test(t, func(t *testing.T) {
			g := newGame(t, func(c *Config) {
				c.SnapshotEvery = every
				c.Capture = func() (func(context.Context) error, error) { return nil, errBroken }
			})
			g.clock.advance(TickLength)
			if err := g.Stop(); !errors.Is(err, errBroken) {
				t.Errorf("Stop() = %v", err)
			}
		})
	}
}

func TestRecoveryCanBeInterrupted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := crash(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		r := recovery{store: s, rules: testGames(t), logger: slog.New(slog.DiscardHandler), lease: store.Lease{Match: matchID}, hashEvery: HashEvery}
		if _, err := r.game(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("game() = %v", err)
		}
	})
}

// halfGame fails in one step of a snapshot.
type halfGame struct {
	Game
	hash, capture, pack error
}

func (g halfGame) Hash() (kernel.Hash, error) { return kernel.Hash{}, g.hash }

func (g halfGame) Capture() (func() ([]byte, error), error) {
	return func() ([]byte, error) { return nil, g.pack }, g.capture
}

func TestFirstSnapshotFails(t *testing.T) {
	for _, broken := range []halfGame{{hash: errBroken}, {capture: errBroken}, {pack: errBroken}} {
		rules := testGames(t)
		build := rules.New
		rules.New = func(setup Setup) (Game, error) {
			game, err := build(setup)
			broken.Game = game
			return broken, err
		}
		rules.Restore = func([]byte, kernel.Tick) (Game, error) { return broken, nil }
		r := recovery{store: newMemory(), rules: rules, logger: slog.New(slog.DiscardHandler), lease: store.Lease{Match: matchID}, hashEvery: HashEvery}
		if _, err := r.game(t.Context()); !errors.Is(err, errBroken) {
			t.Errorf("game() = %v", err)
		}
		if _, err := rules.open(store.Snapshot{RulesetVersion: "1"}, 0); err == nil {
			t.Error("a snapshot without a hash was accepted")
		}
	}
}

func TestHostDefaults(t *testing.T) {
	h := NewHost(HostConfig{})
	if h.config.Clock == nil || h.config.Logger == nil || h.config.Clock.After(time.Hour) == nil {
		t.Errorf("config = %+v", h.config)
	}
}

func (s *memory) takeAway() { s.set(func() { s.token++ }) }

func (s *memory) giveBack() { s.set(func() { s.held = false }) }

// This is a part of the check of task P2-12, which TestPausedOwnerCannotWrite finishes with a database.
func TestLostLeaseStopsTheMatch(t *testing.T) {
	for name, notice := range map[string]func(*testing.T, *server){
		"renewal": func(_ *testing.T, v *server) { v.ticks(int(leaseTime / renewalsPerLease / TickLength)) },
		"command": func(t *testing.T, v *server) {
			_, err := v.running(t).Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{1}, []byte("ok"))
			if !errors.Is(err, ErrStopped) {
				t.Errorf("a command got %v", err)
			}
		},
		"snapshot":   func(_ *testing.T, v *server) { v.ticks(20) },
		"state hash": func(_ *testing.T, v *server) { v.ticks(5) },
	} {
		synctest.Test(t, func(t *testing.T) {
			s := newMemory()
			v := startServer(t, s, func(c *HostConfig) {
				if c.SnapshotEvery = 20; name == "state hash" {
					c.HashEvery = 15
				}
			})
			v.ticks(10)
			m := v.running(t)
			s.takeAway()
			notice(t, v)
			synctest.Wait()
			select {
			case <-m.Done():
			default:
				t.Fatalf("%s: the match goes on", name)
			}
			if !errors.Is(m.Err(), store.ErrLeaseLost) || len(s.stored) != 0 || s.newest() != 0 || !s.held {
				t.Errorf("%s: error %v, %d commands, newest snapshot at %d", name, m.Err(), len(s.stored), s.newest())
			}
			s.giveBack() // The other server is gone, so this one takes over again.
			v.ticks(10)
			if v.running(t) == m || s.token != 3 {
				t.Errorf("%s: the match did not start again, token %d", name, s.token)
			}
			v.stop()
			if s.held {
				t.Errorf("%s: the lease was not released", name)
			}
		})
	}
}

func TestLeaseRunsOutWithoutADatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		m := v.running(t)
		v.ticks(int(leaseTime/TickLength) - 10)              // Renewed after 5 and 10 seconds.
		if at := s.match.CurrentTick; at != 49 && at != 50 { // The renewal is due at the same time as tick 50.
			t.Errorf("recorded tick %d", s.match.CurrentTick)
		}
		s.set(func() { s.fail = func(string) error { return errDatabase } })
		v.ticks(int(leaseTime/TickLength) - 26)
		select {
		case <-m.Done():
			t.Fatal("the match stopped while its lease was good")
		default:
		}
		v.wantLog(t, "lease not renewed")
		v.ticks(30)
		if err := m.Stop(); !errors.Is(err, store.ErrLeaseLost) || !errors.Is(err, errDatabase) {
			t.Errorf("Stop() = %v", err)
		}
		v.wantLog(t, "lease not released")
		s.set(func() { s.fail, s.held = nil, false })
		v.ticks(6)
		v.running(t)
		v.stop()
	})
}

// A lease that is lost during a long recovery ends it.
func TestLostLeaseStopsARecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := crash(t)
		slow := make(chan struct{})
		once := false
		v := startServer(t, s, func(c *HostConfig) {
			restore := c.Rules.Restore
			c.Rules.Restore = func(snapshot []byte, end kernel.Tick) (Game, error) {
				if !once {
					once = true
					held(slow)
				}
				return restore(snapshot, end)
			}
		})
		s.takeAway()
		v.clock.advance(leaseTime)
		close(slow)
		synctest.Wait()
		v.wantLog(t, "belongs to another server")
		if _, ok := v.Match(matchID); ok {
			t.Error("the match runs without a lease")
		}
		s.giveBack()
		v.ticks(10)
		v.running(t)
		v.stop()
	})
}
