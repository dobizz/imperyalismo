package match

import (
	"context"
	"errors"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// HashEvery is how many ticks usually lie between two recorded hashes: 1 minute.
	HashEvery kernel.Tick = 300
	// hashTimeout is the longest that storing them may take. It is well below leaseTime, because the lease cannot be renewed
	// meanwhile.
	hashTimeout = 5 * time.Second
)

// hashLog brings the hashes of a match to the store. Only the goroutine of the match uses it. One write runs at a time, in a
// goroutine of its own, and the match never waits for it.
type hashLog struct {
	pending []store.StateHash // Not stored yet, from the oldest on.
	writing int               // How many of them a write holds.
	saved   chan error        // Has room for the one result, so that the writer never waits.
}

// recordHash notes the hash of the state if it is due, and stores it in the background. A write that failed is made good by
// the next one.
func (m *Match) recordHash(tick kernel.Tick) error {
	if m.config.StateHash == nil || tick%m.config.HashEvery != 0 {
		return nil
	}
	hash, err := m.config.StateHash()
	if err != nil {
		return err
	}
	m.hashes.pending = append(m.hashes.pending, hash)
	if m.hashes.writing == 0 {
		list := m.hashes.pending
		m.hashes.writing = len(list)
		go func() { m.hashes.saved <- m.writeHashes(list) }()
	}
	return nil
}

// writeHashes must not end with the match, so it has a time limit of its own.
func (m *Match) writeHashes(list []store.StateHash) error {
	ctx, cancel := context.WithTimeout(context.Background(), hashTimeout)
	defer cancel()
	return guard(func() error { return m.config.SaveHashes(ctx, list) })
}

// finishHashes notes how a write went. As with a snapshot, only the loss of the lease stops the match: without a hash the
// verification of the match is less exact, and nothing else.
func (m *Match) finishHashes(err error) error {
	written := m.hashes.writing
	m.hashes.writing = 0
	if errors.Is(err, store.ErrLeaseLost) {
		return err
	}
	if err != nil {
		m.config.Logger.Error("state hashes not saved", "hashes", written, "error", err)
		return nil
	}
	m.hashes.pending = m.hashes.pending[written:]
	return nil
}

// flushHashes stores what is left when the match stops.
func (m *Match) flushHashes() error {
	m.hashes.writing = len(m.hashes.pending)
	if m.hashes.writing == 0 {
		return nil
	}
	return m.finishHashes(m.writeHashes(m.hashes.pending))
}

// hashedGame works out the hash of a tick only once, because the log and a snapshot often need the same one. Between two
// ticks the hash cannot change: it leaves out commands that wait.
type hashedGame struct {
	Game
	known bool
	tick  kernel.Tick
	hash  kernel.Hash
}

func (g *hashedGame) Hash() (kernel.Hash, error) {
	if g.known && g.tick == g.Tick() {
		return g.hash, nil
	}
	hash, err := g.Game.Hash()
	g.known, g.tick, g.hash = err == nil, g.Tick(), hash
	return hash, err
}
