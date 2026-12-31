package match

import (
	"context"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// waiter waits for the result of a command. Only the goroutine of the match uses the fields but told.
type waiter struct {
	seat    kernel.Seat
	id      kernel.CommandID
	outcome *Ran
	told    chan Ran // Has room for the one result.
}

// Order is [Match.Submit] for an agent of the player of a seat, which has no socket on which the result could come. So it waits
// until the command has run and the viewers of the match have been shown that tick: the agent never knows a result before a
// browser could. The result of a repeated command that has run already comes at once, without a tick, as for a browser.
//
// The command is an ordinary one of the seat. Only its source in the log says that an agent gave it. It is not taken if the
// grant of the agent does not count any more, which the log decides when it stores the command, see [store.Store.SaveCommands]:
// then the error is ErrRefused. If the command is accepted, a caretaker of the seat goes, and stays away as after a visit.
//
// After any other error the command may still run. Give it again with the same ID to learn what became of it.
func (m *Match) Order(ctx context.Context, seat kernel.Seat, right store.AgentRight, id kernel.CommandID, payload []byte) (Ran, error) {
	w := &waiter{seat: seat, id: id, told: make(chan Ran, 1)}
	defer func() {
		// An error means that the match has ended.
		_ = m.call(context.WithoutCancel(ctx), func() { m.waiters = withoutWaiter(m.waiters, w) })
	}()
	receipt, err := m.submit(ctx, seat, pendingCommand{source: store.SourceMCP, agent: &right}, id, payload, func() error {
		if m.config.Over != nil && m.config.Over(seat) != nil {
			return ErrGameOver
		}
		m.waiters = append(m.waiters, w)
		return nil
	})
	switch {
	case err != nil:
		return Ran{}, err
	case receipt.Result != kernel.Waiting:
		return Ran{ID: id, Result: receipt.Result}, nil
	}
	select {
	case ran := <-w.told:
		return ran, nil
	case <-m.done:
	case <-ctx.Done():
		return Ran{}, ctx.Err()
	}
	select {
	case ran := <-w.told: // Right before the match ended.
		return ran, nil
	default:
		return Ran{}, ErrStopped
	}
}

func withoutWaiter(list []*waiter, w *waiter) (rest []*waiter) {
	for _, x := range list {
		if x != w {
			rest = append(rest, x)
		}
	}
	return rest
}

// tellWaiters gives the results of the ticks that the viewers have been shown to those who wait for them.
func (m *Match) tellWaiters() {
	for _, w := range m.waiters {
		if w.outcome != nil {
			w.told <- *w.outcome
			w.outcome = nil // A command runs only once.
		}
	}
}

// Try says what would become of a command from a seat if it ran now, without anything happening. The seat must come from the
// server. As for [Match.Preview], the match only waits for a copy of its state. Commands that wait to run are not part of it. An
// error says more than a player may know, but for ErrGameOver and ErrNoView, which are those of [Match.Look].
func (m *Match) Try(ctx context.Context, seat kernel.Seat, payload []byte) (kernel.Result, error) {
	var run func() (kernel.Result, error)
	if err := m.ask(ctx, seat, func() error {
		if m.config.Try == nil {
			return ErrNoView
		}
		var ok bool
		var err error
		if run, ok, err = m.config.Try(seat, payload); err == nil && !ok {
			return ErrNoView
		}
		return err
	}); err != nil {
		return 0, err
	}
	if ctx.Err() != nil {
		return 0, ctx.Err() // Nobody waits for it any more.
	}
	var result kernel.Result
	err := guard(func() error {
		var err error
		result, err = run()
		return err
	})
	return result, err
}
