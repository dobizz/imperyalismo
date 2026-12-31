package match

import (
	"context"
	"errors"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// ErrNotAway reports a seat that needs no caretaker: its player is here, was so not long ago, or has no such seat any more.
var ErrNotAway = errors.New("the player of the seat is not away")

// presence is what the match itself has seen of whoever controls a seat.
type presence struct {
	here int         // Viewers that are attached.
	left kernel.Tick // When the last one went, or the player gave an order without one.
}

// Away reports whether the player of a seat has been away for so long that a caretaker looks after the nation. Nobody else may
// learn it. The answer may be out of date at once: only [Match.Caretake] and [Care.Submit] decide.
func (m *Match) Away(seat kernel.Seat) bool {
	if m.config.CaretakerAfter <= 0 || m.config.LastVisit == nil {
		return false
	}
	last, ok := m.config.LastVisit(seat)
	if !ok {
		return false
	}
	m.presenceLock.Lock()
	defer m.presenceLock.Unlock()
	seen := m.present[seat]
	return seen.here == 0 && m.Tick()-max(last, seen.left) >= m.config.CaretakerAfter
}

// arrive notes that whoever controls a seat is here, and sends its caretaker away. It runs in the goroutine of the match, like
// every command that a caretaker gives. So none is accepted after it.
func (m *Match) arrive(seat kernel.Seat) {
	m.presenceLock.Lock()
	seen := m.present[seat]
	seen.here++
	m.present[seat] = seen
	m.presenceLock.Unlock()
	m.relieve(seat)
}

// relieve sends the caretaker of a seat away. It runs in the goroutine of the match.
func (m *Match) relieve(seat kernel.Seat) {
	for _, c := range m.cares {
		if c.watching.seat == seat {
			c.end()
			c.dismissed()
		}
	}
}

// contact notes that an agent of the player has just given an order, or the player has confirmed one. That is no visit, but the nation is looked after, so its
// caretaker goes, and none comes for as long as after a visit. It runs in the goroutine of the match.
func (m *Match) contact(seat kernel.Seat) {
	m.presenceLock.Lock()
	seen := m.present[seat]
	seen.left = m.Tick()
	m.present[seat] = seen
	m.presenceLock.Unlock()
	m.relieve(seat)
}

func (m *Match) leave(seat kernel.Seat) {
	m.presenceLock.Lock()
	defer m.presenceLock.Unlock()
	seen := m.present[seat]
	m.present[seat] = presence{here: seen.here - 1, left: m.Tick()}
}

// Care is the right of a bot to look after the seat of a player who is away. The seat stays that of the player.
type Care struct {
	match     *Match
	watching  *viewer
	dismissed func()
}

// Caretake lets a bot watch a seat whose player is away, and give commands for it, until the player comes back, End is called
// or the match ends. It returns ErrNotAway if the player is not away.
//
// When the player comes back, dismissed is called in the goroutine of the match, before the player sees anything. It must be
// quick. Nothing is shown to v after that, and no command is accepted.
func (m *Match) Caretake(ctx context.Context, seat kernel.Seat, v Viewer, dismissed func()) (*Care, error) {
	c := &Care{match: m, dismissed: dismissed}
	var err error
	callErr := m.call(ctx, func() {
		if !m.Away(seat) {
			err = ErrNotAway
			return
		}
		if c.watching, err = m.watch(seat, v); err == nil {
			m.cares = append(m.cares, c)
			v.View(c.watching.feed, nil)
		}
	})
	if err = errors.Join(callErr, err); err != nil {
		return nil, err
	}
	return c, nil
}

// Submit is like [Match.Submit] for a command of the caretaker. It returns ErrNotAway, and the command never runs, if the
// player has come back. A command that was accepted before that runs in its tick, which is a few ahead.
func (c *Care) Submit(ctx context.Context, id kernel.CommandID, payload []byte) (kernel.Receipt, error) {
	return c.match.submit(ctx, c.watching.seat, pendingCommand{source: store.SourceBot}, id, payload, func() error {
		if !c.match.cares.has(c) || !c.match.Away(c.watching.seat) {
			return ErrNotAway
		}
		return nil
	})
}

// End stops the caretaker. Once it returns, nothing is shown to it any more. It must not be called from View.
func (c *Care) End() {
	_ = c.match.call(context.Background(), c.end) // An error means that the match has ended.
}

// end runs in the goroutine of the match.
func (c *Care) end() {
	c.match.cares = c.match.cares.without(c)
	c.match.forget(c.watching)
}

// cares are the caretakers of a match.
type cares []*Care

func (list cares) has(c *Care) bool {
	for _, x := range list {
		if x == c {
			return true
		}
	}
	return false
}

// without returns another list, so that the old one can still be gone through.
func (list cares) without(c *Care) (rest cares) {
	for _, x := range list {
		if x != c {
			rest = append(rest, x)
		}
	}
	return rest
}
