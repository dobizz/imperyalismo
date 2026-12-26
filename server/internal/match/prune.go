package match

import (
	"context"
	"log/slog"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// pruneEvery is the time between two looks for commands of a match without an end that nobody needs any more.
	pruneEvery = time.Hour
	// pruneTimeout is the longest that removing some of them may take. It is well below leaseTime, because the lease cannot
	// be renewed meanwhile.
	pruneTimeout = 5 * time.Second
)

// prune removes old commands from the log of a match until ctx ends. The match does not wait for it and does not need it, so
// after a failure it only tries again the next time. If the lease is lost, nothing is removed, and whoever renews it stops
// the match.
func (h *Host) prune(ctx context.Context, lease store.Lease, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.config.Clock.After(pruneEvery):
		}
		total := 0
		for {
			removed, err := h.pruneSome(ctx, lease)
			total += removed
			if err != nil && ctx.Err() == nil {
				logger.Warn("old commands not removed", "error", err)
			}
			if err != nil || removed == 0 {
				break
			}
		}
		if total > 0 {
			logger.Info("old commands removed", "commands", total)
		}
	}
}

func (h *Host) pruneSome(ctx context.Context, lease store.Lease) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, pruneTimeout)
	defer cancel()
	return h.config.Store.PruneCommands(ctx, lease)
}
