package match

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// TickLength is the real time between two ticks.
	TickLength = 200 * time.Millisecond
	// MaxCatchUp is how many ticks a late match runs in one go. It skips the rest of the lost time, so
	// that players never see the world jump and an overloaded server can recover.
	MaxCatchUp = 5
)

var (
	// ErrStopped reports a call to a match that has ended.
	ErrStopped = errors.New("the match has stopped")
	// ErrPanic reports a panic inside a match.
	ErrPanic = errors.New("panic in the match")
	// ErrConfig reports a Config without a required field.
	ErrConfig = errors.New("incomplete match config")
)

// Simulation is the part of a [kernel.Loop] that a match needs.
type Simulation interface {
	Step() error
	Tick() kernel.Tick
}

// Commands is the part of a [kernel.Queue] that a match needs.
type Commands interface {
	Reserve(seat kernel.Seat, id kernel.CommandID, payload []byte) (receipt kernel.Receipt, fresh bool, err error)
	Place(ahead kernel.Tick) []kernel.Command
	Commit(sequence kernel.Sequence) error
	Release(sequence kernel.Sequence)
	Outcomes() []kernel.Outcome
}

// Config describes a match. The match owns the simulation and the commands from Start on: nothing else
// may use them, except OnTick and after the match has stopped.
type Config struct {
	Simulation Simulation
	Commands   Commands
	// Log stores every command before it runs.
	Log Log
	// Capture may be nil. It copies the state for a snapshot. It runs in the goroutine of the match, so it
	// leaves the slow work to save, which runs in another one.
	Capture func() (save func(context.Context) error, err error)
	// SnapshotEvery is how many ticks lie between two snapshots, or 0 for the usual number.
	SnapshotEvery kernel.Tick
	// StateHash may be nil. It returns the hash of the state, which must stay secret. It runs in the goroutine of the match.
	StateHash func() (store.StateHash, error)
	// SaveHashes stores what StateHash returned, in any goroutine. After an error it gets the same hashes again.
	SaveHashes func(ctx context.Context, hashes []store.StateHash) error
	// HashEvery is how many ticks lie between two hashes, or 0 for the usual number.
	HashEvery kernel.Tick
	// Clock is SystemClock if nil.
	Clock Clock
	// Logger may be nil. It gets the errors of the simulation, which players must not see.
	Logger *slog.Logger
	// Feed may be nil, and then nobody can watch the match. It returns the start of a feed with what a
	// seat may see, and whether the seat has a nation.
	Feed func(seat kernel.Seat) (*vision.Feed, bool)
	// Preview may be nil. It copies the state and returns what works out, in any goroutine, what the standing orders of a
	// seat would do now, and whether the seat has a nation.
	Preview func(seat kernel.Seat, request *pb.PreviewOrders) (run func() (*pb.OrdersPreview, error), ok bool, err error)
	// Try may be nil. It copies the state and returns what finds out, in any goroutine, what would become of a command, and
	// whether the seat has a nation.
	Try func(seat kernel.Seat, payload []byte) (run func() (kernel.Result, error), ok bool, err error)
	// Cedes may be nil. It says whether a command of a seat would give away the land of its nation or put it under another one.
	// unsure means that nobody can say it yet.
	Cedes func(seat kernel.Seat, payload []byte) (gives, unsure bool)
	// Journal may be nil. It returns a copy of what a seat may read about the last days, and whether the seat has a nation.
	Journal func(seat kernel.Seat) ([]vision.Entry, bool)
	// Over may be nil. It returns how the game is over for a seat, or nil while its nation plays.
	Over func(seat kernel.Seat) *pb.GameOver
	// Ended may be nil. It reports whether the whole match is over, which stops it like Stop does.
	Ended func() bool
	// CaretakerAfter is how long the match must have gone on without the player of a seat before a caretaker may look after
	// it, or 0 if none ever does. LastVisit returns the last tick at which the player is known to have been here, before this
	// match ran on this server, and whether a player controls the seat. It is called in any goroutine, also in that of the
	// match, so it must be quick. If it is nil, no caretaker comes.
	CaretakerAfter kernel.Tick
	LastVisit      func(seat kernel.Seat) (tick kernel.Tick, ok bool)
	// OnTick may be nil. It is called after every tick with the results of the commands that ran. It
	// runs in the goroutine of the match, so it must be quick and must not call methods of the Match.
	// An error stops the match.
	OnTick func(tick kernel.Tick, outcomes []kernel.Outcome) error
}

// Match runs one match in one goroutine. Its methods may be called from any goroutine.
type Match struct {
	config   Config
	requests chan func()
	cancel   context.CancelFunc
	done     chan struct{}
	err      error // Written before done is closed.
	tick     atomic.Int64

	toldTo sync.Mutex
	// told holds the last report of each seat for as long as the match runs here.
	told map[kernel.Seat]told

	presenceLock sync.Mutex
	// present holds the seats at which somebody was since the match runs here.
	present map[kernel.Seat]presence

	// Only the goroutine of the match uses these.
	paused bool
	due    time.Time        // When the next tick is due.
	wake   <-chan time.Time // Receives a value at that time, or is nil.
	log    commandLog
	// viewers are in the order in which they came.
	viewers []*viewer
	// cares holds the caretakers, whose viewers are among the others.
	cares cares
	looks looks
	// waiters are those who wait for the result of a command without a socket, and contacts has their commands that have not
	// run yet.
	waiters  []*waiter
	contacts map[kernel.Sequence]bool
	// snapshots holds the result of a save. It has room for the only one, so that the saver never waits.
	snapshots    chan error
	snapshotting bool
	nextSnapshot kernel.Tick
	hashes       hashLog
}

// Start begins to run a match. The first tick is due after one TickLength. The match runs until Stop is
// called, the context ends, the match is over or the simulation fails. If store.ErrLeaseLost is the cause of the end of the
// context, the match belongs to somebody else and stops without a last snapshot.
func Start(ctx context.Context, config Config) (*Match, error) {
	if config.Simulation == nil || config.Commands == nil || config.Log == nil {
		return nil, ErrConfig
	}
	if config.Clock == nil {
		config.Clock = SystemClock{}
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	if config.SnapshotEvery == 0 {
		config.SnapshotEvery = snapshotEvery
	}
	if config.HashEvery == 0 {
		config.HashEvery = HashEvery
	}
	ctx, cancel := context.WithCancel(ctx)
	m := &Match{
		config: config, requests: make(chan func()), cancel: cancel, done: make(chan struct{}), log: newCommandLog(),
		told: map[kernel.Seat]told{}, present: map[kernel.Seat]presence{}, contacts: map[kernel.Sequence]bool{},
		snapshots: make(chan error, 1), nextSnapshot: config.Simulation.Tick() + config.SnapshotEvery,
		hashes: hashLog{saved: make(chan error, 1)},
	}
	m.tick.Store(int64(config.Simulation.Tick()))
	m.schedule()
	go m.run(ctx)
	return m, nil
}

// Stop ends the match after the tick that is running, takes a last snapshot and returns the same as Err. It
// may be called more than once.
func (m *Match) Stop() error {
	m.cancel()
	<-m.done
	return m.err
}

// Tick returns the last tick that ran completely.
func (m *Match) Tick() kernel.Tick { return kernel.Tick(m.tick.Load()) }

// Done returns a channel that is closed when the match has ended.
func (m *Match) Done() <-chan struct{} { return m.done }

// Err returns the error that ended the match. It is nil while the match runs and after a normal stop.
func (m *Match) Err() error {
	select {
	case <-m.done:
		return m.err
	default:
		return nil
	}
}

// Pause stops the ticks. When it returns, no tick is running.
func (m *Match) Pause(ctx context.Context) error {
	return m.call(ctx, func() {
		m.paused = true
		m.wake = nil
	})
}

// Resume continues a paused match. The time in between is not caught up.
func (m *Match) Resume(ctx context.Context) error {
	return m.call(ctx, func() {
		if m.paused {
			m.paused = false
			m.schedule()
		}
	})
}

// call runs f in the goroutine of the match, between ticks, and waits for it. If it returns an error, f
// did not run or was not finished, and never will be.
func (m *Match) call(ctx context.Context, f func()) error {
	finished := make(chan struct{})
	select {
	case m.requests <- func() { f(); close(finished) }:
	case <-m.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
	// The match has taken the request, so this takes no longer than f.
	select {
	case <-finished:
	case <-m.done:
	}
	select {
	case <-finished: // Perhaps right before the match ended.
		return nil
	default:
		return ErrStopped
	}
}

func (m *Match) run(ctx context.Context) {
	defer close(m.done)
	defer m.cancel()
	m.err = guard(func() error { return m.loop(ctx) })
	// Nothing may be written once the match has ended.
	if m.log.saving {
		m.err = errors.Join(m.err, guard(func() error { return m.finishSave(<-m.log.saved) }))
	}
	if m.snapshotting {
		m.err = errors.Join(m.err, m.finishSnapshot(<-m.snapshots))
	}
	if m.hashes.writing > 0 {
		m.err = errors.Join(m.err, m.finishHashes(<-m.hashes.saved))
	}
	if m.err == nil {
		m.err = guard(m.stop)
	}
	if m.err != nil {
		m.config.Logger.Error("match failed", "tick", m.config.Simulation.Tick(), "error", m.err)
	}
}

// guard turns a panic into an error. Without it, a bug in one match would end the process and with it
// every other match.
func guard(f func() error) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("%w: %v\n%s", ErrPanic, reason, debug.Stack())
		}
	}()
	return f()
}

func (m *Match) loop(ctx context.Context) error {
	for !m.ended() {
		var err error
		select {
		case <-ctx.Done():
			if cause := context.Cause(ctx); errors.Is(cause, store.ErrLeaseLost) {
				return cause
			}
			return nil
		case request := <-m.requests:
			request()
		case <-m.wake:
			err = m.catchUp(ctx)
		case result := <-m.log.saved:
			if err = m.finishSave(result); err == nil {
				m.save()
			}
		case result := <-m.snapshots:
			err = m.finishSnapshot(result)
		case result := <-m.hashes.saved:
			err = m.finishHashes(result)
		case <-m.log.retry:
			m.log.retry = nil
			m.save()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// schedule makes the next tick due one TickLength from now.
func (m *Match) schedule() {
	m.due = m.config.Clock.Now().Add(TickLength)
	m.wake = m.config.Clock.After(TickLength)
}

// catchUp runs every tick that is due, but at most MaxCatchUp.
func (m *Match) catchUp(ctx context.Context) error {
	now := m.config.Clock.Now()
	ticks := int64(0)
	if late := now.Sub(m.due); late >= 0 {
		ticks = int64(late/TickLength) + 1
	}
	if ticks > MaxCatchUp {
		m.config.Logger.Warn("match fell behind", "tick", m.config.Simulation.Tick(), "skipped_ticks", ticks-MaxCatchUp)
		ticks = MaxCatchUp
		m.due = now.Add(TickLength)
	} else {
		m.due = m.due.Add(time.Duration(ticks) * TickLength)
	}
	for range ticks {
		if ctx.Err() != nil {
			return nil
		}
		if err := m.config.Simulation.Step(); err != nil {
			return err
		}
		tick := m.config.Simulation.Tick()
		m.tick.Store(int64(tick))
		m.noteOutcomes(tick)
		if m.config.OnTick != nil {
			if err := m.config.OnTick(tick, m.config.Commands.Outcomes()); err != nil {
				return fmt.Errorf("after tick %d: %w", tick, err)
			}
		}
		if err := m.recordHash(tick); err != nil {
			return err
		}
		if m.ended() { // Those who lost in this tick too hear of it in stop.
			return nil
		}
		m.dismiss()
		if tick >= m.nextSnapshot && !m.snapshotting {
			if err := m.startSnapshot(tick); err != nil {
				return err
			}
		}
	}
	if ticks > 0 {
		m.show()
	}
	m.wake = m.config.Clock.After(m.due.Sub(m.config.Clock.Now()))
	return nil
}
