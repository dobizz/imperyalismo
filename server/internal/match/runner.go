package match

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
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
	Submit(seat kernel.Seat, id kernel.CommandID, payload []byte) (kernel.Receipt, error)
	Outcomes() []kernel.Outcome
}

// Config describes a match. The match owns the simulation and the commands from Start on: nothing else
// may use them, except OnTick and after the match has stopped.
type Config struct {
	Simulation Simulation
	Commands   Commands
	// Clock is SystemClock if nil.
	Clock Clock
	// Logger may be nil. It gets the errors of the simulation, which players must not see.
	Logger *slog.Logger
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

	// Only the goroutine of the match uses these.
	paused bool
	due    time.Time        // When the next tick is due.
	wake   <-chan time.Time // Receives a value at that time, or is nil.
}

// Start begins to run a match. The first tick is due after one TickLength. The match runs until Stop is
// called, the context ends or the simulation fails.
func Start(ctx context.Context, config Config) (*Match, error) {
	if config.Simulation == nil || config.Commands == nil {
		return nil, ErrConfig
	}
	if config.Clock == nil {
		config.Clock = SystemClock{}
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(ctx)
	m := &Match{config: config, requests: make(chan func()), cancel: cancel, done: make(chan struct{})}
	m.schedule()
	go m.run(ctx)
	return m, nil
}

// Stop ends the match after the tick that is running, waits for it and returns the same as Err. It may
// be called more than once.
func (m *Match) Stop() error {
	m.cancel()
	<-m.done
	return m.err
}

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

// Submit gives the match a command from a seat, which must come from the session of the player. A
// paused match accepts commands and runs them once it continues. OnTick gets the result.
func (m *Match) Submit(
	ctx context.Context, seat kernel.Seat, id kernel.CommandID, payload []byte,
) (receipt kernel.Receipt, err error) {
	if callErr := m.call(ctx, func() { receipt, err = m.config.Commands.Submit(seat, id, payload) }); callErr != nil {
		return kernel.Receipt{}, callErr
	}
	return receipt, err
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
	defer func() {
		// Without this, a bug in one match would end the process and with it every other match.
		if reason := recover(); reason != nil {
			m.err = fmt.Errorf("%w: %v\n%s", ErrPanic, reason, debug.Stack())
		}
		if m.err != nil {
			m.config.Logger.Error("match failed", "tick", m.config.Simulation.Tick(), "error", m.err)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-m.requests:
			request()
		case <-m.wake:
			if m.err = m.catchUp(ctx); m.err != nil {
				return
			}
		}
	}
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
		if m.config.OnTick == nil {
			continue
		}
		if err := m.config.OnTick(m.config.Simulation.Tick(), m.config.Commands.Outcomes()); err != nil {
			return fmt.Errorf("after tick %d: %w", m.config.Simulation.Tick(), err)
		}
	}
	m.wake = m.config.Clock.After(m.due.Sub(m.config.Clock.Now()))
	return nil
}
