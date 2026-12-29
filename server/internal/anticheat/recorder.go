package anticheat

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// saveEvery is the time between two writes, and saveTimeout the longest that one may take.
	saveEvery   = 10 * time.Second
	saveTimeout = 5 * time.Second
	// mostPending is how many signals wait for the database at most. More are dropped.
	mostPending = 1000
	// rhythmEvery is the time between two looks at the command log, and rhythmTimeout the longest that one match may take.
	rhythmEvery   = time.Hour
	rhythmTimeout = 30 * time.Second
	// forgetAfter is how long nothing must have happened until what was counted is forgotten. It is longer than every window.
	forgetAfter = 25 * time.Hour
)

// Store is where the signals go and the command log is. [store.Store] implements it.
type Store interface {
	SaveSignals(ctx context.Context, signals []store.Signal) error
	Rhythms(ctx context.Context, match store.MatchID, q store.RhythmQuery) ([]store.Rhythm, error)
}

// Config describes a Recorder. Only Store is required.
type Config struct {
	Store Store
	// Running returns the matches that run on this server.
	Running func() []store.MatchID
	Logger  *slog.Logger
}

// Recorder counts what players do and records signals. Its methods may be called from any goroutine, also from that of a match:
// they only count in memory. Run brings the signals to the database. What was counted and not yet a signal is lost with a restart,
// and so are signals that the database does not take for long.
type Recorder struct {
	config Config

	mu      sync.Mutex
	counts  map[countKey]*count
	trades  map[pairKey]*dealings
	pending []store.Signal
	dropped int
}

type countKey struct {
	kind  string
	match store.MatchID
	user  store.UserID
}

// count holds the ticks of the latest events of one kind.
type count struct {
	ticks   []kernel.Tick
	touched time.Time
}

// New returns a Recorder.
func New(config Config) *Recorder {
	config.Logger = cmp.Or(config.Logger, slog.New(slog.DiscardHandler))
	if config.Running == nil {
		config.Running = func() []store.MatchID { return nil }
	}
	return &Recorder{config: config, counts: map[countKey]*count{}, trades: map[pairKey]*dealings{}}
}

// InvalidTarget notes that a command of a player had a target that is missing, hidden or not under the player's control. The
// server does not tell these apart, so it does not say here either which it was.
func (r *Recorder) InvalidTarget(match store.MatchID, user store.UserID, tick kernel.Tick) {
	r.count(countKey{HiddenTargets, match, user}, tick, hiddenTargets, hiddenWindow)
}

// Malformed notes that a socket of a player closed over malformed input.
func (r *Recorder) Malformed(match store.MatchID, user store.UserID, tick kernel.Tick) {
	r.count(countKey{MalformedInputs, match, user}, tick, malformedInputs, malformedWindow)
}

// count makes a signal of the most-th event within a window, and then starts again.
func (r *Recorder) count(key countKey, tick kernel.Tick, most int, window kernel.Tick) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.counts[key]
	if c == nil {
		c = &count{}
		r.counts[key] = c
	}
	c.touched = time.Now()
	if len(c.ticks) == most-1 && tick-c.ticks[0] <= window {
		r.add(store.Signal{User: key.user, Match: key.match, Kind: key.kind}, struct {
			Count     int         `json:"count"`
			FirstTick kernel.Tick `json:"first_tick"`
			LastTick  kernel.Tick `json:"last_tick"`
		}{most, c.ticks[0], tick})
		c.ticks = c.ticks[:0]
		return
	}
	if len(c.ticks) == most-1 {
		copy(c.ticks, c.ticks[1:])
		c.ticks = c.ticks[:most-2]
	}
	c.ticks = append(c.ticks, tick)
}

// add puts a signal in the line for the database. The caller holds the lock.
func (r *Recorder) add(s store.Signal, evidence any) {
	if len(r.pending) >= mostPending {
		r.dropped++
		return
	}
	s.Weight = weights[s.Kind]
	s.Evidence, _ = json.Marshal(evidence) // Numbers and words, which cannot fail.
	r.pending = append(r.pending, s)
}

type pairKey struct {
	match store.MatchID
	// low is the player in the seat with the lower number. An account is part of the key, because a seat can pass to another.
	low, high store.UserID
}

// dealings are the trades of two players that were far from the market price.
type dealings struct {
	list    []gift
	touched time.Time
}

// gift is what a trade gave the player in the higher seat for nothing, or the other one if it is negative.
type gift struct {
	tick   kernel.Tick
	amount kernel.Quantity
}

// Sold notes a trade between two players. A trade near the market price is forgotten at once.
func (r *Recorder) Sold(match store.MatchID, tick kernel.Tick, buyer, seller store.Seat, sale trade.SeatSale) {
	if sale.Worth <= 0 || sale.Paid < farPrice*sale.Worth && sale.Worth < farPrice*sale.Paid || buyer.User == seller.User {
		return
	}
	low, high, amount := buyer, seller, sale.Paid-sale.Worth // The buyer gives what it pays too much.
	if low.No > high.No {
		low, high, amount = high, low, -amount
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := pairKey{match, low.User, high.User}
	d := r.trades[key]
	if d == nil {
		d = &dealings{}
		r.trades[key] = d
	}
	d.touched = time.Now()
	d.list = append(d.list, gift{tick, amount})
	from := max(0, len(d.list)-mostTrades)
	for tick-d.list[from].tick > lopsidedWindow {
		from++
	}
	d.list = append(d.list[:0], d.list[from:]...)
	net, all := kernel.Quantity(0), kernel.Quantity(0)
	for _, g := range d.list {
		net += g.amount
		all += max(g.amount, -g.amount)
	}
	giver, taker := low, high
	if net < 0 {
		giver, taker, net = high, low, -net
	}
	if len(d.list) < lopsidedTrades || net < lopsidedGift || net < all/100*lopsidedShare {
		return
	}
	for _, side := range []struct {
		role         string
		one, partner store.Seat
	}{{"gave", giver, taker}, {"received", taker, giver}} {
		r.add(store.Signal{User: side.one.User, Match: match, Kind: OneSidedTrades}, struct {
			Role      string      `json:"role"`
			Seat      int         `json:"seat"`
			Partner   int         `json:"partner_seat"`
			Trades    int         `json:"trades"`
			Ducats    int64       `json:"ducats"`
			FirstTick kernel.Tick `json:"first_tick"`
			LastTick  kernel.Tick `json:"last_tick"`
		}{side.role, side.one.No, side.partner.No, len(d.list), int64(net / kernel.One), d.list[0].tick, tick})
	}
	d.list = d.list[:0]
}

// Run stores the signals and looks at the command log of the running matches until ctx ends. Then it stores what is left.
func (r *Recorder) Run(ctx context.Context) {
	save, look := time.NewTicker(saveEvery), time.NewTicker(rhythmEvery)
	defer save.Stop()
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			r.save(context.WithoutCancel(ctx))
			return
		case <-save.C:
			r.save(ctx)
		case <-look.C:
			for _, match := range r.config.Running() {
				r.look(ctx, match)
			}
			r.forget(time.Now())
		}
	}
}

// save stores the signals that wait. If that fails, they wait for the next time.
func (r *Recorder) save(ctx context.Context) {
	r.mu.Lock()
	batch, dropped := r.pending, r.dropped
	r.pending, r.dropped = nil, 0
	r.mu.Unlock()
	if dropped > 0 {
		r.config.Logger.Warn("abuse signals dropped", "signals", dropped)
	}
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	err := r.config.Store.SaveSignals(ctx, batch)
	if err == nil {
		return
	}
	r.config.Logger.Warn("abuse signals not saved", "signals", len(batch), "error", err)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending = append(batch, r.pending...)
	if more := len(r.pending) - mostPending; more > 0 {
		r.pending = r.pending[:mostPending]
		r.dropped += more
	}
}

// look judges when the players of a match send commands.
func (r *Recorder) look(ctx context.Context, match store.MatchID) {
	query, cancel := context.WithTimeout(ctx, rhythmTimeout)
	defer cancel()
	list, err := r.config.Store.Rhythms(query, match, rhythms)
	if err != nil {
		if ctx.Err() == nil {
			r.config.Logger.Warn("rhythm of commands not read", "match", string(match), "error", err)
		}
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range list {
		if x.Pauses >= steadyPauses && x.Steady*100 >= x.Pauses*steadyShare {
			r.add(store.Signal{User: x.User, Match: match, Kind: ConstantPace}, struct {
				Pauses int   `json:"pauses"`
				Steady int   `json:"steady"`
				Median int64 `json:"median_ms"`
			}{x.Pauses, x.Steady, x.Median.Milliseconds()})
		}
		if x.Rest < restLeast {
			r.add(store.Signal{User: x.User, Match: match, Kind: NoRest}, struct {
				Hours    int   `json:"hours"`
				Commands int   `json:"commands"`
				Rest     int64 `json:"longest_break_minutes"`
			}{int(restWindow.Hours()), x.Commands, int64(x.Rest.Minutes())})
		}
	}
}

// forget drops what was counted about those who have done nothing more for long.
func (r *Recorder) forget(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, c := range r.counts {
		if now.Sub(c.touched) > forgetAfter {
			delete(r.counts, key)
		}
	}
	for key, d := range r.trades {
		if now.Sub(d.touched) > forgetAfter {
			delete(r.trades, key)
		}
	}
}
