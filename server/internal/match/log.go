package match

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// saveTimeout is the longest that one write may take.
	saveTimeout = 5 * time.Second
	// saveRetry is the time between a failed write and the next one.
	saveRetry = time.Second
	// maxDelay is how many ticks ahead a command is placed at most. It is longer than saveTimeout, so a
	// write that succeeds at all is in time in the end.
	maxDelay kernel.Tick = 32
)

// ErrRefused reports a command that the log does not take: the seat is empty, or it has used the ID for a
// command so long ago that the result is forgotten, or the grant of the agent does not count any more. The
// command never runs.
var ErrRefused = errors.New("the command log refused the command")

// Log stores commands before they run. [store.Store] implements it for each match.
type Log interface {
	// SaveCommands stores all commands or none, and returns the sequences of those that the log now
	// holds. The rest it refuses for good. A command that it has already is moved to the new tick. After
	// an error, nobody knows what was stored, except that store.ErrLeaseLost means nothing.
	SaveCommands(ctx context.Context, commands []store.Command) (saved []int64, err error)
}

// commandLog brings commands from the queue to the log and back. Only the goroutine of the match uses it.
//
// One write runs at a time, in a goroutine of its own, and holds every command that is reserved. While it
// runs the match goes on. If it takes so long that the tick of a command is over, the command and all
// after it get a later tick and are written again, so the log always says when a command really runs and
// sequences always rise. A failed write is repeated until it succeeds or the match stops, which it does when the lease ends, because the
// database may have stored the commands all the same: to report a failure and then replay them after a
// crash would be worse than to be late.
type commandLog struct {
	pending map[kernel.Sequence]*pendingCommand // For lookup only.
	delay   kernel.Tick
	saving  bool
	saved   chan saveResult  // Has room for the one result, so that the writer never waits.
	retry   <-chan time.Time // Receives a value when a failed write is due again, or is nil.
}

// pendingCommand is a reserved command that somebody waits for.
type pendingCommand struct {
	source store.Source
	// agent is asked for only by the first write. If that fails, nobody knows whether the command is stored, and to refuse one
	// that is would make the match another one than its log.
	agent *store.AgentRight
	// contact says that the player has nobody else at the match, but looks after the nation with this command.
	contact bool
	done    chan struct{} // Closed once the fields below are final.
	receipt kernel.Receipt
	err     error
}

type saveResult struct {
	commands []store.Command
	saved    []int64
	err      error
}

func newCommandLog() commandLog {
	return commandLog{
		pending: map[kernel.Sequence]*pendingCommand{}, delay: kernel.MinDelay, saved: make(chan saveResult, 1),
	}
}

// Submit gives the match a command from a seat, which must come from the session of the player, and waits
// until the command is stored and certain to run. A paused match accepts commands and runs them once it
// continues. OnTick gets the result.
//
// If ctx ends first or the match stops, the command may still run. Submit it again with the same ID to
// learn what became of it.
func (m *Match) Submit(
	ctx context.Context, seat kernel.Seat, source store.Source, id kernel.CommandID, payload []byte,
) (kernel.Receipt, error) {
	return m.submit(ctx, seat, pendingCommand{source: source}, id, payload, func() error { return nil })
}

// submit is Submit, unless refuse returns an error. That is called in the goroutine of the match, right before the match takes
// the command.
func (m *Match) submit(
	ctx context.Context, seat kernel.Seat, from pendingCommand, id kernel.CommandID, payload []byte, refuse func() error,
) (receipt kernel.Receipt, err error) {
	var pending *pendingCommand
	if callErr := m.call(ctx, func() {
		if err = refuse(); err != nil {
			return
		}
		var fresh bool
		if receipt, fresh, err = m.config.Commands.Reserve(seat, id, payload); fresh {
			from.done = make(chan struct{})
			m.log.pending[receipt.Sequence] = &from
			m.save()
		}
		pending = m.log.pending[receipt.Sequence] // Also that of a repeat, or nil.
	}); callErr != nil {
		return kernel.Receipt{}, callErr
	}
	if err != nil || pending == nil {
		return receipt, err
	}
	select {
	case <-pending.done:
	case <-m.done:
	case <-ctx.Done():
		return kernel.Receipt{}, ctx.Err()
	}
	select {
	case <-pending.done: // Perhaps right before the match ended.
		return pending.receipt, pending.err
	default:
		return kernel.Receipt{}, ErrStopped
	}
}

// save starts to write all reserved commands, unless a write is running or has to wait.
func (m *Match) save() {
	if m.log.saving || m.log.retry != nil {
		return
	}
	placed := m.config.Commands.Place(m.log.delay)
	if len(placed) == 0 {
		return
	}
	commands := make([]store.Command, len(placed))
	for i, c := range placed {
		pending := m.log.pending[c.Sequence]
		commands[i] = store.Command{
			Sequence: int64(c.Sequence), Tick: int64(c.Tick), Seat: int(c.Seat),
			Source: pending.source, ID: store.CommandID(c.ID), Payload: c.Payload, Agent: pending.agent,
		}
		pending.agent = nil
	}
	m.log.saving = true
	go func() {
		// The write must not end with the match, or nobody would know whether it went through.
		ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
		defer cancel()
		saved, err := m.config.Log.SaveCommands(ctx, commands)
		m.log.saved <- saveResult{commands, saved, err}
	}()
}

// finishSave hands the commands that a write has stored to the queue.
func (m *Match) finishSave(result saveResult) error {
	m.log.saving = false
	if errors.Is(result.err, store.ErrLeaseLost) {
		return result.err
	}
	if result.err != nil {
		m.config.Logger.Warn("commands not stored yet", "commands", len(result.commands), "error", result.err)
		m.log.retry = m.config.Clock.After(saveRetry)
		return nil
	}
	// First what the log has refused, or a command that comes too late would keep it for the next write, which does not ask for
	// the grant of an agent again.
	stored := slices.DeleteFunc(result.commands, func(c store.Command) bool {
		refused := !slices.Contains(result.saved, c.Sequence)
		if refused {
			m.config.Commands.Release(kernel.Sequence(c.Sequence))
			m.answer(kernel.Sequence(c.Sequence), kernel.Receipt{}, ErrRefused)
		}
		return refused
	})
	for _, c := range stored {
		sequence := kernel.Sequence(c.Sequence)
		err := m.config.Commands.Commit(sequence)
		if errors.Is(err, kernel.ErrTooLate) {
			m.log.delay = min(2*m.log.delay, maxDelay)
			return nil // This one and the rest stay reserved for the next write.
		}
		if err != nil {
			return err
		}
		if m.log.pending[sequence].contact {
			m.contacts[sequence] = true
		}
		m.answer(sequence, kernel.Receipt{Tick: kernel.Tick(c.Tick), Sequence: sequence}, nil)
	}
	m.log.delay = kernel.MinDelay
	return nil
}

func (m *Match) answer(sequence kernel.Sequence, receipt kernel.Receipt, err error) {
	pending := m.log.pending[sequence]
	delete(m.log.pending, sequence)
	pending.receipt, pending.err = receipt, err
	close(pending.done)
}
