package match

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// scanEvery is the time between two looks for matches that have to run.
	scanEvery = time.Second
	// seatsEvery is the time between two looks at who controls the seats of a match.
	seatsEvery = 5 * time.Second
)

// HostConfig describes a Host. Only Store and Rules are required.
type HostConfig struct {
	Store  Store
	Rules  Rules
	Clock  Clock
	Logger *slog.Logger
	// SnapshotEvery is the same as in Config.
	SnapshotEvery kernel.Tick
}

// Host runs all matches that have started. It finds them in the database, so a match that starts in the
// lobby runs a moment later, and after a restart the matches go on. It is safe for concurrent use.
type Host struct {
	config HostConfig

	mu      sync.Mutex
	running map[store.MatchID]*Running
	// taken holds the matches that this host works on, and those that it has given up.
	taken map[store.MatchID]bool
}

// Running is a match that a Host runs.
type Running struct {
	*Match
	seats atomic.Pointer[[]store.Seat]
}

// Seats returns who controls each taken seat, as of a few seconds ago at most. A seat keeps its nation for
// the whole match, but a bot takes over from a player who deletes the account or leaves. The rules never
// notice, so it plays no part in the state. Whoever sends commands for a seat must look here first. The
// slice must not be changed.
func (r *Running) Seats() []store.Seat { return *r.seats.Load() }

// NewHost returns a Host. Call Run to start it.
func NewHost(config HostConfig) *Host {
	if config.Clock == nil {
		config.Clock = SystemClock{}
	}
	config.Logger = cmp.Or(config.Logger, slog.New(slog.DiscardHandler))
	return &Host{config: config, running: map[store.MatchID]*Running{}, taken: map[store.MatchID]bool{}}
}

// Match returns a match that is running here, and whether there is one.
func (h *Host) Match(id store.MatchID) (*Running, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.running[id]
	return r, ok
}

// Run runs matches until ctx ends, and returns once all of them have stopped and are saved.
func (h *Host) Run(ctx context.Context) {
	var matches sync.WaitGroup
	defer matches.Wait()
	failing := false
	for {
		ids, err := h.config.Store.MatchesToRun(ctx)
		if ctx.Err() != nil {
			return
		}
		if (err != nil) != failing { // Not every second again.
			failing = err != nil
			h.config.Logger.Warn("looking for matches", "works", !failing, "error", err)
		}
		for _, id := range ids {
			if h.take(id) {
				matches.Go(func() { h.host(ctx, id) })
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-h.config.Clock.After(scanEvery):
		}
	}
}

func (h *Host) take(id store.MatchID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.taken[id] {
		return false
	}
	h.taken[id] = true
	return true
}

// host runs one match until it stops. If the database was the problem, the match is tried again. After
// any other error it would only fail in the same way, so this host leaves it alone.
func (h *Host) host(ctx context.Context, id store.MatchID) {
	logger := h.config.Logger.With("match", string(id))
	err := guard(func() error { return h.run(ctx, id, logger) })
	if err != nil && ctx.Err() == nil {
		logger.Error("match does not run", "error", err)
	}
	if err == nil || errors.Is(err, errStorage) {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.taken, id)
	}
}

func (h *Host) run(ctx context.Context, id store.MatchID, logger *slog.Logger) error {
	r := recovery{store: h.config.Store, rules: h.config.Rules, logger: logger, id: id}
	game, err := r.game(ctx)
	if err != nil {
		return err
	}
	running := &Running{}
	if err := h.readSeats(ctx, id, running); err != nil {
		return err
	}
	tick := game.Tick() // The match owns the game from here on.
	running.Match, err = Start(ctx, Config{
		Simulation: game, Commands: game, Log: matchLog{h.config.Store, id}, Clock: h.config.Clock, Logger: logger,
		SnapshotEvery: h.config.SnapshotEvery,
		Capture: func() (func(context.Context) error, error) {
			pack, err := r.capture(game)
			return func(ctx context.Context) error {
				snapshot, err := pack()
				if err != nil {
					return err
				}
				return h.config.Store.SaveSnapshot(ctx, id, snapshot)
			}, err
		},
	})
	if err != nil {
		return err
	}
	h.publish(id, running)
	defer h.publish(id, nil)
	logger.Info("match runs", "tick", tick)
	for {
		select {
		case <-running.Done():
			return running.Err()
		case <-h.config.Clock.After(seatsEvery):
			if err := h.readSeats(ctx, id, running); err != nil && ctx.Err() == nil {
				logger.Warn("seats not read", "error", err)
			}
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

func (h *Host) readSeats(ctx context.Context, id store.MatchID, running *Running) error {
	m, err := h.config.Store.Match(ctx, id)
	if err != nil {
		return errors.Join(errStorage, err)
	}
	running.seats.Store(&m.Seats)
	return nil
}

// matchLog is the command log of one match.
type matchLog struct {
	store Store
	id    store.MatchID
}

func (l matchLog) SaveCommands(ctx context.Context, commands []store.Command) ([]int64, error) {
	return l.store.SaveCommands(ctx, l.id, commands)
}
