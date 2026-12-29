package match

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// maxDiscrepancies is how many things that do not add up are written down. More of them would not tell more.
const maxDiscrepancies = 50

// auditedGame proves after every economy tick that goods, money and debts are conserved. It does so within the step, so that
// nothing of a tick that does not add up is shown, hashed or saved. The rules have checks of their own in the middle of a
// tick. When one of those fails, the step ends in the same way.
type auditedGame struct {
	Game
	// good is the last tick that is known to add up.
	good kernel.Tick
}

// audited returns a game with an audit. It must add up now, as a new one does, or one from a snapshot, which is checked when
// it is read.
func audited(game Game) Game { return &auditedGame{game, game.Tick()} }

// Step runs the next tick. If the ledger does not add up, the error is a [mismatch], and the game must not go on.
func (g *auditedGame) Step() error {
	tick := g.Tick() + 1
	err := g.Game.Step()
	if err == nil && tick%kernel.Tick(kernel.Economy) != 0 {
		return nil
	}
	var found []economy.Discrepancy
	// Amounts that are too large to add up are a mismatch too, unless the rules only failed to multiply some.
	refused, large := errors.Is(err, economy.ErrNotConserved), errors.Is(err, kernel.ErrOverflow)
	if err == nil || refused || large {
		found = g.Audit()
	}
	if refused || len(found) > 0 {
		return &mismatch{tick: tick, good: g.good, found: found, cause: err}
	}
	if err == nil {
		g.good = tick
	}
	return err
}

// mismatch reports goods, money or debts that appeared or vanished. Everything in it is secret.
type mismatch struct {
	// tick is the one after which the ledger did not add up, and good the last one before it after which it did.
	tick, good kernel.Tick
	found      []economy.Discrepancy
	// cause is the error of the rules, or nil if only the audit noticed.
	cause error
}

func (m *mismatch) Error() string {
	text := fmt.Sprintf("the ledger does not add up at tick %d", m.tick)
	if m.cause != nil {
		text += ": " + m.cause.Error()
	}
	return text
}

func (m *mismatch) Unwrap() error { return m.cause }

// record returns what is stored about the pause of the match.
func (m *mismatch) record() (store.Pause, error) {
	details := struct {
		LastGoodTick  kernel.Tick           `json:"last_good_tick"`
		Found         int                   `json:"found"`
		Discrepancies []economy.Discrepancy `json:"discrepancies"`
		Error         string                `json:"error,omitempty"`
	}{m.good, len(m.found), m.found[:min(len(m.found), maxDiscrepancies)], ""}
	if m.cause != nil {
		details.Error = m.cause.Error()
	}
	data, err := json.Marshal(details)
	return store.Pause{Tick: int64(m.tick), Details: data}, err
}

// pause raises the alarm about a match whose ledger does not add up, and stores that it is paused. Until that has worked it
// tries again and again, because a match that counts as running would go on after a restart. It returns nil once the match is
// paused, and an error if the lease is lost or the server stops before. Then whoever runs the match next plays the ticks since
// the last snapshot again, and finds the mismatch again if the rules or the log are the cause.
func (h *Host) pause(ctx context.Context, lease store.Lease, found *mismatch, logger *slog.Logger) error {
	record, err := found.record()
	if err != nil {
		return errors.Join(found, err)
	}
	logger.Error("the ledger does not add up, so the match is paused", "tick", record.Tick, "details", string(record.Details))
	h.config.Metrics.Mismatch(string(lease.Match), record.Tick)
	for {
		err := h.savePause(ctx, lease, record)
		if err == nil || errors.Is(err, store.ErrLeaseLost) {
			return err
		}
		logger.Warn("pause not saved", "error", err)
		select {
		case <-ctx.Done():
			if cause := context.Cause(ctx); errors.Is(cause, store.ErrLeaseLost) {
				return cause
			}
			return errors.Join(found, err)
		case <-h.config.Clock.After(renewTimeout):
		}
	}
}

// savePause works even if the server is stopping.
func (h *Host) savePause(ctx context.Context, lease store.Lease, record store.Pause) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
	defer cancel()
	return h.config.Store.PauseMatch(ctx, lease, record)
}
