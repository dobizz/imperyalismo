package match

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	// scanEvery is the time between two looks for matches that have to run.
	scanEvery = time.Second
	// leaseTime is how long a match stays with a server that gives no sign of life.
	leaseTime = 15 * time.Second
	// renewalsPerLease is how often a lease is renewed in that time. The seats are read as often.
	renewalsPerLease = 3
	// renewTimeout is the longest that a renewal may take, and the pause after one that failed.
	renewTimeout = time.Second
	// claimTimeout is the longest that claiming matches or giving one back may take.
	claimTimeout = 5 * time.Second
)

// HostConfig describes a Host. Only Store and Rules are required.
type HostConfig struct {
	Store  Store
	Rules  Rules
	Clock  Clock
	Logger *slog.Logger
	// SnapshotEvery is the same as in Config.
	SnapshotEvery kernel.Tick
	// HashEvery is the same as in Config.
	HashEvery kernel.Tick
	// LeaseTime is how long a lease lasts without being renewed, or 0 for the usual time.
	LeaseTime time.Duration
	// CaretakerAfter is the same as in Config.
	CaretakerAfter kernel.Tick
	// Metrics may be nil.
	Metrics *telemetry.Matches
	// Trades may be nil. It is told of the trades between players, and must not change the match.
	Trades Trades
}

// Trades looks for signs of cheating in trades between two players. Sold is called in the goroutine of a match, so it must be
// quick and never wait for anything.
type Trades interface {
	Sold(match store.MatchID, tick kernel.Tick, buyer, seller store.Seat, sale trade.SeatSale)
}

// Host runs all matches that have started. It finds them in the database, so a match that starts in the
// lobby runs a moment later, and after a restart the matches go on. Several servers can share a database: each match belongs to the one that
// holds its lease. It is safe for concurrent use.
type Host struct {
	config HostConfig
	owner  string

	mu      sync.Mutex
	running map[store.MatchID]*Running
	// taken holds the matches that this host works on, and those that it has given up.
	taken map[store.MatchID]bool

	// suspended has the matches of other rules that the log has told of. Only Run uses it.
	suspended map[store.MatchID]bool
}

// Running is a match that a Host runs.
type Running struct {
	*Match
	seats atomic.Pointer[[]store.Seat]
	// fell has a value if somebody has lost since the last time that the database heard of it.
	fell chan struct{}
	// reading is held while the seats are read, so that an older answer never replaces a newer one.
	reading sync.Mutex

	mu     sync.Mutex
	stored []store.Seat  // As in the database.
	visits map[int]int64 // As in the database, by seat. Nobody but the match may learn them.
	// orders holds the last order of an agent of each seat that is in the log from before the match ran here.
	orders map[int]int64
	losers []store.Elimination
	saved  int // How many of the losers the database has.
}

// Seats returns who controls each taken seat, as of a few seconds ago at most, but whose nation has lost at once. A seat keeps its nation for
// the whole match, but a bot takes over from a player who deletes the account or leaves, and a player who joins late from
// a bot. The rules never notice, so it plays no part in the state. Whoever sends commands for a seat must look here first. The
// slice must not be changed.
func (r *Running) Seats() []store.Seat { return *r.seats.Load() }

// NewHost returns a Host. Call Run to start it.
func NewHost(config HostConfig) *Host {
	if config.Clock == nil {
		config.Clock = SystemClock{}
	}
	config.HashEvery = cmp.Or(config.HashEvery, HashEvery)
	config.LeaseTime = cmp.Or(config.LeaseTime, leaseTime)
	config.Logger = cmp.Or(config.Logger, slog.New(slog.DiscardHandler))
	if config.Metrics == nil {
		config.Metrics = telemetry.NewMetrics().Matches()
	}
	return &Host{config: config, owner: rand.Text(), running: map[store.MatchID]*Running{}, taken: map[store.MatchID]bool{}}
}

// Match returns a match that is running here, and whether there is one.
func (h *Host) Match(id store.MatchID) (*Running, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.running[id]
	return r, ok
}

// SeatsChanged reads the seats of a match now, if it runs here, so that a change in the lobby holds at once. It works without:
// the seats are read with every renewal of the lease, which is how a match on another server hears of the change.
func (h *Host) SeatsChanged(ctx context.Context, id store.MatchID) {
	running, ok := h.Match(id)
	if !ok {
		return
	}
	// The change is made, so it must be heard of even if whoever made it is gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), renewTimeout)
	defer cancel()
	if _, err := h.readSeats(ctx, id, running); err != nil {
		h.config.Logger.Warn("seats not read", "match", string(id), "error", err)
	}
}

// Matches returns all matches that are running here. The map belongs to the caller.
func (h *Host) Matches() map[store.MatchID]*Running {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.running)
}

// Run runs matches until ctx ends, and returns once all of them have stopped and are saved.
func (h *Host) Run(ctx context.Context) {
	var matches sync.WaitGroup
	defer matches.Wait()
	matches.Go(func() { h.clear(ctx) })
	failing := false
	for {
		claimed := h.config.Clock.Now() // Before the claim, so that the lease lasts longer than we think.
		leases, err := h.claim(ctx)
		for _, lease := range leases {
			h.take(lease.Match)
			matches.Go(func() { h.host(ctx, lease, claimed) })
		}
		if err == nil {
			err = h.notice(ctx)
		}
		if ctx.Err() == nil && (err != nil) != failing { // Not every second again.
			failing = err != nil
			h.config.Logger.Warn("looking for matches", "works", !failing, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-h.config.Clock.After(scanEvery):
		}
	}
}

func (h *Host) claim(ctx context.Context) ([]store.Lease, error) {
	ctx, cancel := context.WithTimeout(ctx, claimTimeout)
	defer cancel()
	return h.config.Store.ClaimMatches(ctx, h.owner, h.config.Rules.id(), h.config.LeaseTime, h.untouchable())
}

func (h *Host) take(id store.MatchID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.taken[id] = true
}

// untouchable returns the matches that this host must not claim.
func (h *Host) untouchable() []store.MatchID {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Collect(maps.Keys(h.taken))
}

// host runs one match until it stops or the lease is lost, and gives the lease back. If the match is just
// not ours any more, or the database was the problem, it can be claimed again. After any other error it
// would only fail in the same way, so this host leaves it alone. A match whose ledger does not add up is paused instead, and
// nobody claims it until it is resumed.
func (h *Host) host(ctx context.Context, lease store.Lease, claimed time.Time) {
	logger := h.config.Logger.With("match", string(lease.Match), "token", lease.Token)
	owning, lose := context.WithCancelCause(ctx)
	running := &Running{fell: make(chan struct{}, 1)}
	var renewals sync.WaitGroup
	renewals.Go(func() { h.keep(owning, lease, claimed, running, lose, logger) })
	err := guard(func() error { return h.run(owning, lease, running, logger) })
	if cause := context.Cause(owning); errors.Is(cause, store.ErrLeaseLost) {
		err = cause // Whatever else went wrong is a result of this.
	} else if found, ok := errors.AsType[*mismatch](err); ok {
		err = h.pause(owning, lease, found, logger) // The lease is still renewed.
	}
	lose(nil)
	renewals.Wait()
	if err != nil && ctx.Err() == nil {
		logger.Error("match does not run", "error", err)
	}
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
	defer cancel()
	if err := h.config.Store.ReleaseLease(release, lease); err != nil {
		logger.Warn("lease not released", "error", err) // It runs out.
	}
	if err == nil || errors.Is(err, errStorage) || errors.Is(err, store.ErrLeaseLost) {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.taken, lease.Match)
	}
}

// keep renews a lease and reads the seats until ctx ends. If the match belongs to somebody else, or the
// lease runs out without an answer from the database, it calls lose.
func (h *Host) keep(
	ctx context.Context, lease store.Lease, renewed time.Time, running *Running,
	lose context.CancelCauseFunc, logger *slog.Logger,
) {
	pause := h.config.LeaseTime / renewalsPerLease
	next := pause
	due := h.config.Clock.After(next)
	for {
		select {
		case <-ctx.Done():
			return
		case <-running.fell:
			// If this fails, the next renewal tries again.
			h.trySaveLosers(ctx, lease, running, logger)
			continue
		case <-due:
		}
		now := h.config.Clock.Now()
		err := h.renew(ctx, lease, running, logger)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, store.ErrLeaseLost):
			lose(err)
			return
		case err == nil:
			renewed, next = now, pause
			due = h.config.Clock.After(next)
			continue
		}
		logger.Warn("lease not renewed", "error", err)
		next = min(renewTimeout, pause)
		if h.config.Clock.Now().Sub(renewed) >= h.config.LeaseTime {
			lose(fmt.Errorf("%w, or may do so: %w", store.ErrLeaseLost, err))
			return
		}
		due = h.config.Clock.After(next)
	}
}

func (h *Host) trySaveLosers(ctx context.Context, lease store.Lease, running *Running, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	if err := h.saveLosers(ctx, lease, running); err != nil && ctx.Err() == nil {
		logger.Warn("eliminations not saved", "error", err)
	}
}

func (h *Host) renew(ctx context.Context, lease store.Lease, running *Running, logger *slog.Logger) error {
	ctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	tick := int64(0) // Ignored while the match still recovers.
	if m, ok := h.Match(lease.Match); ok {
		tick = int64(m.Tick())
	}
	if err := h.config.Store.RenewLease(ctx, lease, h.config.LeaseTime, tick); err != nil {
		return err
	}
	if _, err := h.readSeats(ctx, lease.Match, running); err != nil && ctx.Err() == nil {
		logger.Warn("seats not read", "error", err)
	}
	h.trySaveLosers(ctx, lease, running, logger)
	return nil
}

func (h *Host) run(ctx context.Context, lease store.Lease, running *Running, logger *slog.Logger) error {
	r := recovery{store: h.config.Store, rules: h.config.Rules, logger: logger, lease: lease, hashEvery: h.config.HashEvery}
	game, err := r.game(ctx)
	if err != nil {
		return err
	}
	stored, err := h.readSeats(ctx, lease.Match, running)
	if err != nil {
		return err
	}
	if running.orders, err = h.config.Store.LastAgentCommands(ctx, lease.Match); err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	running.lost(losers(game)) // The server before may have stopped before it could save them.
	game = &hashedGame{Game: game}
	tick := game.Tick() // The match owns the game from here on.
	running.Match, err = Start(ctx, Config{
		Simulation: game, Commands: game, Log: matchLog{h.config.Store, lease}, Clock: h.config.Clock, Logger: logger,
		Feed:          game.Feed,
		Preview:       game.PreviewOrders,
		Try:           game.Try,
		Cedes:         game.Cedes,
		Journal:       game.Journal,
		SnapshotEvery: h.config.SnapshotEvery,
		StateHash:     func() (store.StateHash, error) { return r.hash(game) },
		SaveHashes:    r.saveHashes,
		HashEvery:     h.config.HashEvery,
		Over:          func(seat kernel.Seat) *pb.GameOver { return GameOver(game, seat) },
		Ended:         func() bool { _, over := game.Over(); return over },

		CaretakerAfter: h.config.CaretakerAfter, LastVisit: running.lastVisit,
		OnTick: func(tick kernel.Tick, _ []kernel.Outcome) error {
			running.lost(losers(game))
			h.reportTrades(lease.Match, tick, running.Seats(), game)
			return nil
		},
		Capture: func() (func(context.Context) error, error) {
			pack, err := r.capture(game)
			return func(ctx context.Context) error {
				snapshot, err := pack()
				if err != nil {
					return err
				}
				return h.config.Store.SaveSnapshot(ctx, lease, snapshot)
			}, err
		},
	})
	if err != nil {
		return err
	}
	h.publish(lease.Match, running)
	defer h.publish(lease.Match, nil)
	logger.Info("match runs", "tick", tick)
	h.config.Metrics.Runs(string(lease.Match))
	if stored.DurationDays == 0 {
		var pruning sync.WaitGroup
		playing, end := context.WithCancel(ctx)
		pruning.Go(func() { h.prune(playing, lease, logger) })
		defer pruning.Wait()
		defer end()
	}
	<-running.Done()
	if err := running.Err(); err != nil {
		return err
	}
	return h.finish(ctx, lease, game) // The match is done with the game.
}

// reportTrades tells of the trades of an economy tick between two seats that players control.
func (h *Host) reportTrades(id store.MatchID, tick kernel.Tick, seats []store.Seat, game Game) {
	if h.config.Trades == nil || tick%kernel.Tick(kernel.Economy) != 0 {
		return
	}
	player := func(seat kernel.Seat) (store.Seat, bool) {
		at := slices.IndexFunc(seats, func(s store.Seat) bool {
			return s.No == int(seat) && s.Controller == store.ControllerHuman && s.User != ""
		})
		if at < 0 {
			return store.Seat{}, false
		}
		return seats[at], true
	}
	for _, sale := range game.Sales() {
		buyer, buys := player(sale.Buyer)
		if seller, sells := player(sale.Seller); buys && sells {
			h.config.Trades.Sold(id, tick, buyer, seller, sale)
		}
	}
}

func (h *Host) publish(id store.MatchID, running *Running) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if running == nil {
		delete(h.running, id)
	} else {
		h.running[id] = running
	}
}

// readSeats reads the match from the database and notes who has its seats. A tutorial that its player has ended stops.
func (h *Host) readSeats(ctx context.Context, id store.MatchID, running *Running) (store.Match, error) {
	running.reading.Lock()
	defer running.reading.Unlock()
	m, err := h.config.Store.Match(ctx, id)
	if err != nil {
		return m, errors.Join(errStorage, err)
	}
	// After the seats: if a seat passes on in between, the visit of the new player is not older than that.
	visits, err := h.config.Store.LastVisits(ctx, id)
	if err != nil {
		return m, errors.Join(errStorage, err)
	}
	running.read(m.Seats, visits)
	if m.Tutorial && m.Status == store.StatusFinished {
		if r, ok := h.Match(id); ok {
			r.cancel() // Its player has ended it.
		}
	}
	return m, nil
}

// matchLog is the command log of one match.
type matchLog struct {
	store Store
	lease store.Lease
}

func (l matchLog) SaveCommands(ctx context.Context, commands []store.Command) ([]int64, error) {
	return l.store.SaveCommands(ctx, l.lease, commands)
}
