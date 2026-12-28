package match

import (
	"context"
	"errors"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// snapshotEvery is how many ticks usually lie between two snapshots: 5 minutes.
	snapshotEvery kernel.Tick = 1500
	// snapshotRetry is how many ticks after a failed snapshot the next one is due.
	snapshotRetry kernel.Tick = 150
	// snapshotTimeout is the longest that storing one may take.
	snapshotTimeout = 10 * time.Second
)

// startSnapshot copies the state and saves it in the background.
func (m *Match) startSnapshot(tick kernel.Tick) error {
	if m.config.Capture == nil {
		return nil
	}
	save, err := m.config.Capture()
	if err != nil {
		return err
	}
	m.snapshotting = true
	m.nextSnapshot = tick + m.config.SnapshotEvery
	go func() { m.snapshots <- saveSnapshot(save) }()
	return nil
}

// finishSnapshot notes how a save went. Any failure but the loss of the lease does not stop the match, because the snapshot before it
// and the command log are enough to recover.
func (m *Match) finishSnapshot(err error) error {
	m.snapshotting = false
	if errors.Is(err, store.ErrLeaseLost) {
		return err
	}
	if err != nil {
		m.config.Logger.Error("snapshot not saved", "error", err)
		m.nextSnapshot = m.config.Simulation.Tick() + min(snapshotRetry, m.config.SnapshotEvery)
	}
	return nil
}

// stop saves the state in which the match stops. If the match is over, it then tells the viewers. Not before: from an older
// snapshot the last ticks would run again, perhaps with other commands, and then somebody else could win. If the snapshot
// could not be saved, the viewers only see that the match has stopped here, and ask again.
func (m *Match) stop() error {
	if m.config.Capture != nil {
		save, err := m.config.Capture()
		if err != nil {
			return err
		}
		failed := saveSnapshot(save)
		if err := m.finishSnapshot(failed); err != nil || failed != nil {
			return err
		}
	}
	if m.ended() {
		m.dismiss()
	}
	return m.flushHashes()
}

// saveSnapshot must not end with the match, so it has a time limit of its own.
func saveSnapshot(save func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), snapshotTimeout)
	defer cancel()
	return guard(func() error { return save(ctx) })
}
