package anticheat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const (
	game   = store.MatchID("match-1")
	minute = kernel.Tick(kernel.Economy)
)

var (
	alice = store.Seat{No: 1, User: "alice", Controller: store.ControllerHuman}
	bob   = store.Seat{No: 2, User: "bob", Controller: store.ControllerHuman}
	carol = store.Seat{No: 3, User: "carol", Controller: store.ControllerHuman}
)

var errDatabase = errors.New("the database is gone")

// memory is a Store.
type memory struct {
	mu      sync.Mutex
	saved   []store.Signal
	rhythms []store.Rhythm
	asked   []store.MatchID
	err     error
	hang    bool // The database does not answer.
}

func (m *memory) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

func (m *memory) SaveSignals(ctx context.Context, signals []store.Signal) error {
	m.mu.Lock()
	hang := m.hang
	m.mu.Unlock()
	if hang {
		<-ctx.Done()
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err == nil {
		m.saved = append(m.saved, signals...)
	}
	return m.err
}

func (m *memory) Rhythms(_ context.Context, match store.MatchID, q store.RhythmQuery) ([]store.Rhythm, error) {
	if q != rhythms {
		return nil, fmt.Errorf("asked for %+v", q)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, match)
	return m.rhythms, m.err
}

// told returns the signals that wait as text.
func told(r *Recorder) (list []string) {
	for _, s := range r.pending {
		list = append(list, fmt.Sprintf("%s %s %s %d %s", s.Match, s.User, s.Kind, s.Weight, s.Evidence))
	}
	return list
}

func want(t *testing.T, r *Recorder, signals ...string) {
	t.Helper()
	if got := told(r); strings.Join(got, "\n") != strings.Join(signals, "\n") {
		t.Errorf("signals:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(signals, "\n"))
	}
}

// sale is a trade in which the seller got some ducats for goods that are worth others.
func sale(paid, worth int64) trade.SeatSale {
	return trade.SeatSale{Paid: kernel.Quantity(paid) * kernel.One, Worth: kernel.Quantity(worth) * kernel.One}
}

// The fixtures of the signals that are counted in memory: what raises each, and the nearest thing that does not. Those that come
// from the command log are in rhythm_test.go.
func TestSignals(t *testing.T) {
	t.Parallel()
	const (
		aliceGave    = `match-1 alice one_sided_trades 30 {"role":"gave","seat":1,"partner_seat":2,"trades":5,"ducats":500,"first_tick":300,"last_tick":1500}`
		bobReceived  = `match-1 bob one_sided_trades 30 {"role":"received","seat":2,"partner_seat":1,"trades":5,"ducats":500,"first_tick":300,"last_tick":1500}`
		bobGave      = `match-1 bob one_sided_trades 30 {"role":"gave","seat":2,"partner_seat":1,"trades":5,"ducats":500,"first_tick":300,"last_tick":1500}`
		aliceReceive = `match-1 alice one_sided_trades 30 {"role":"received","seat":1,"partner_seat":2,"trades":5,"ducats":500,"first_tick":300,"last_tick":1500}`
	)
	trades := func(n int, buyer, seller store.Seat, x trade.SeatSale) func(*Recorder) {
		return func(r *Recorder) {
			for i := range n {
				r.Sold(game, kernel.Tick(i+1)*minute, buyer, seller, x)
			}
		}
	}
	invalid := func(n int, gap kernel.Tick) func(*Recorder) {
		return func(r *Recorder) {
			for i := range n {
				r.InvalidTarget(game, "alice", 10+kernel.Tick(i)*gap)
			}
		}
	}
	malformed := func(n int, gap kernel.Tick) func(*Recorder) {
		return func(r *Recorder) {
			for i := range n {
				r.Malformed(game, "alice", 10+kernel.Tick(i)*gap)
			}
		}
	}
	for name, c := range map[string]struct {
		play func(*Recorder)
		want []string
	}{
		"a script that tries targets": {invalid(30, 2), []string{`match-1 alice hidden_targets 20 {"count":30,"first_tick":10,"last_tick":68}`}},
		"as many as fit in the hour": {
			invalid(30, hiddenWindow/29), []string{`match-1 alice hidden_targets 20 {"count":30,"first_tick":10,"last_tick":17990}`},
		},
		"it goes on":                          {invalid(59, 2), []string{`match-1 alice hidden_targets 20 {"count":30,"first_tick":10,"last_tick":68}`}},
		"a player whose targets often vanish": {invalid(29, 2), nil},
		"the same all day":                    {invalid(600, hiddenWindow/29+1), nil},
		"two players who miss": {func(r *Recorder) {
			for i := range kernel.Tick(29) {
				r.InvalidTarget(game, "alice", i)
				r.InvalidTarget(game, "bob", i)
				r.InvalidTarget("match-2", "alice", i)
			}
		}, nil},

		"a client that sends rubbish":    {malformed(5, 100), []string{`match-1 alice malformed_messages 30 {"count":5,"first_tick":10,"last_tick":410}`}},
		"a client with a rare fault":     {malformed(100, malformedWindow/4+1), nil},
		"a page that was open too long":  {malformed(4, 1), nil},
		"rubbish and targets are apart":  {func(r *Recorder) { malformed(4, 1)(r); invalid(29, 1)(r) }, nil},
		"a gift by paying far too much":  {trades(5, alice, bob, sale(200, 100)), []string{aliceGave, bobReceived}},
		"a gift by selling for nothing":  {trades(5, alice, bob, sale(0, 100)), []string{bobGave, aliceReceive}},
		"the giver has the higher seat":  {trades(5, bob, alice, sale(200, 100)), []string{bobGave, aliceReceive}},
		"a friendly price":               {trades(400, alice, bob, sale(199, 100)), nil},
		"a small discount":               {trades(400, alice, bob, sale(51, 100)), nil},
		"one bad bargain":                {trades(4, alice, bob, sale(9000, 100)), nil},
		"cheap stuff":                    {trades(5, alice, bob, sale(150, 51)), nil},
		"a good that nobody has a price": {trades(9, alice, bob, sale(9000, 0)), nil},
		"bargains on both sides": {func(r *Recorder) {
			for i := range kernel.Tick(300) {
				r.Sold(game, 2*i*minute, alice, bob, sale(300, 100))
				r.Sold(game, (2*i+1)*minute, bob, alice, sale(300, 100))
			}
		}, nil},
		"once a day": {func(r *Recorder) {
			for i := range kernel.Tick(30) {
				r.Sold(game, i*(6*hour+1), alice, bob, sale(300, 100))
			}
		}, nil},
		"dear trades with everybody": {func(r *Recorder) {
			for i := range kernel.Tick(4) {
				r.Sold(game, i*minute, alice, bob, sale(300, 100))
				r.Sold(game, i*minute, alice, carol, sale(300, 100))
			}
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := New(Config{Store: &memory{}})
			c.play(r)
			want(t, r, c.want...)
		})
	}
}

// Only what is far from the price is kept, and not without a limit.
func TestTradesTakeLittleMemory(t *testing.T) {
	t.Parallel()
	r := New(Config{Store: &memory{}})
	for i := range kernel.Tick(1000) {
		r.Sold(game, i, alice, bob, sale(3, 1))
		r.Sold(game, i, bob, alice, sale(3, 1))
		r.Sold(game, i, carol, alice, sale(1, 1))
	}
	if d := r.trades[pairKey{game, "alice", "bob"}]; len(r.trades) != 1 || len(d.list) != mostTrades {
		t.Errorf("%d pairs, %d trades", len(r.trades), len(d.list))
	}
}

func TestRhythms(t *testing.T) {
	t.Parallel()
	r := New(Config{Store: &memory{rhythms: []store.Rhythm{
		{User: "script", Commands: 5000, Rest: 4 * time.Hour, Pauses: 200, Steady: 160, Median: 5 * time.Second},
		{User: "almost", Commands: 5000, Rest: 4 * time.Hour, Pauses: 200, Steady: 159, Median: 5 * time.Second},
		{User: "short", Commands: 200, Rest: 70 * time.Hour, Pauses: 199, Steady: 199, Median: 5 * time.Second},
		{User: "tireless", Commands: 900, Rest: 3*time.Hour - time.Minute, Pauses: 200, Steady: 20},
		{User: "sleeper", Commands: 900, Rest: 3 * time.Hour, Pauses: 200, Steady: 20},
	}}})
	r.look(t.Context(), game)
	want(t, r, `match-1 script constant_pace 40 {"pauses":200,"steady":160,"median_ms":5000}`,
		`match-1 tireless no_rest 40 {"hours":72,"commands":900,"longest_break_minutes":179}`)
}

// run starts a recorder in a bubble. stop ends it and waits.
func run(t *testing.T, m *memory, logs *bytes.Buffer) (r *Recorder, stop func()) {
	r = New(Config{
		Store: m, Running: func() []store.MatchID { return []store.MatchID{game, "match-2"} },
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	return r, func() {
		cancel()
		wait.Receive(t, time.Minute, "the recorder to stop", done) // On the clock of the bubble, which its timers would move for ever.
	}
}

func raise(r *Recorder, user store.UserID) {
	for range malformedInputs {
		r.Malformed(game, user, 1)
	}
}

func TestRunStoresSignals(t *testing.T) {
	t.Parallel()
	wait.LongBubble(t, 2*time.Hour, func(t *testing.T) {
		m, logs := &memory{}, &bytes.Buffer{}
		r, stop := run(t, m, logs)
		raise(r, "alice")
		time.Sleep(saveEvery + 1)
		synctest.Wait()
		if len(m.saved) != 1 {
			t.Errorf("saved %+v", m.saved)
		}
		m.set(func() { m.rhythms = []store.Rhythm{{User: "bob", Rest: time.Minute, Commands: 5}} })
		time.Sleep(rhythmEvery + saveEvery)
		synctest.Wait()
		if len(m.asked) != 2 || len(m.saved) != 3 || m.saved[2].Match != "match-2" || m.saved[2].Kind != NoRest {
			t.Errorf("asked about %v and saved %+v", m.asked, m.saved)
		}
		raise(r, "carol")
		stop() // What waits is still saved.
		if len(m.saved) != 4 || logs.Len() != 0 {
			t.Errorf("saved %+v, log %s", m.saved, logs)
		}
	})
}

// Without a database nobody waits, nothing is said about who it is, and the signals are there once it is back.
func TestADatabaseThatFails(t *testing.T) {
	t.Parallel()
	wait.LongBubble(t, 2*time.Hour, func(t *testing.T) {
		m, logs := &memory{hang: true}, &bytes.Buffer{}
		r, stop := run(t, m, logs)
		raise(r, "alice")
		time.Sleep(saveEvery + time.Second)
		began := time.Now()
		raise(r, "bob") // While a write hangs.
		if time.Since(began) != 0 {
			t.Error("the match waited for the database")
		}
		time.Sleep(saveTimeout)
		synctest.Wait()
		m.set(func() { m.hang, m.err = false, errDatabase })
		time.Sleep(rhythmEvery)
		synctest.Wait()
		m.set(func() { m.err = nil })
		time.Sleep(saveEvery)
		synctest.Wait()
		stop()
		if len(m.saved) != 2 || m.saved[0].User != "alice" || m.saved[1].User != "bob" {
			t.Errorf("saved %+v", m.saved)
		}
		if text := logs.String(); !strings.Contains(text, "not saved") || !strings.Contains(text, "rhythm of commands not read") ||
			strings.Contains(text, "alice") || strings.Contains(text, "bob") {
			t.Errorf("log:\n%s", text)
		}
	})
}

func TestTooManySignalsAreDropped(t *testing.T) {
	t.Parallel()
	logs := &bytes.Buffer{}
	m := &memory{err: errDatabase}
	r := New(Config{Store: m, Logger: slog.New(slog.NewTextHandler(logs, nil))})
	for i := range mostPending + 5 {
		raise(r, store.UserID(fmt.Sprint(i)))
	}
	if len(r.pending) != mostPending || r.dropped != 5 {
		t.Errorf("%d wait, %d dropped", len(r.pending), r.dropped)
	}
	batch := r.pending
	r.pending = nil
	raise(r, "newer")
	r.pending = append(batch, r.pending...) // As if they came during a write.
	r.save(t.Context())
	if len(r.pending) != mostPending || r.dropped != 1 || !strings.Contains(logs.String(), "signals=5") {
		t.Errorf("%d wait, %d dropped, log:\n%s", len(r.pending), r.dropped, logs)
	}
}

// Memory holds only those who did something lately.
func TestForget(t *testing.T) {
	t.Parallel()
	r := New(Config{Store: &memory{}})
	r.InvalidTarget(game, "alice", 1)
	r.Sold(game, 1, alice, bob, sale(3, 1))
	r.forget(time.Now().Add(forgetAfter - time.Minute))
	if len(r.counts) != 1 || len(r.trades) != 1 {
		t.Error("forgotten too early")
	}
	r.forget(time.Now().Add(forgetAfter + time.Minute))
	if len(r.counts) != 0 || len(r.trades) != 0 {
		t.Error("not forgotten")
	}
	for _, window := range []kernel.Tick{hiddenWindow, malformedWindow, lopsidedWindow} {
		if time.Duration(window/hour)*time.Hour >= forgetAfter {
			t.Errorf("a window of %d ticks is longer than the memory", window)
		}
	}
}

func TestWithoutMatches(t *testing.T) {
	t.Parallel()
	if list := New(Config{Store: &memory{}}).config.Running(); len(list) != 0 {
		t.Errorf("runs %v", list)
	}
}
