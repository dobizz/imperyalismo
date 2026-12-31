package match

import (
	"context"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// clearEvery is the time between two looks for matches that ended so long ago that their log and chat must go.
	clearEvery = time.Hour
	// clearTimeout is the longest that finding them or removing some of one may take.
	clearTimeout = 5 * time.Second
)

// clear removes the log and the chat of matches that ended long ago, until ctx ends. The first time is an hour after the
// start, when the matches that run here have long recovered. Every server does it. The store sees to it that they do not get
// in each other's way. Whatever fails is tried again the next time.
func (h *Host) clear(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.config.Clock.After(clearEvery):
		}
		h.pruneCalls(ctx)
		expired, err := h.expired(ctx)
		if err != nil {
			if ctx.Err() == nil {
				h.config.Logger.Warn("matches that ended long ago not found", "error", err)
			}
			continue
		}
		for _, id := range expired {
			h.clearMatch(ctx, id)
		}
	}
}

func (h *Host) expired(ctx context.Context) ([]store.MatchID, error) {
	ctx, cancel := context.WithTimeout(ctx, clearTimeout)
	defer cancel()
	return h.config.Store.ExpiredMatches(ctx)
}

// clearMatch removes all that there is to remove of one match, in parts.
func (h *Host) clearMatch(ctx context.Context, id store.MatchID) {
	logger := h.config.Logger.With("match", string(id))
	var total store.Cleared
	for ctx.Err() == nil {
		removed, err := h.clearSome(ctx, id)
		if err != nil && ctx.Err() == nil {
			logger.Warn("match that ended long ago not cleared", "error", err)
		}
		if err != nil || removed == (store.Cleared{}) {
			break
		}
		total.Commands += removed.Commands
		total.Hashes += removed.Hashes
		total.Snapshots += removed.Snapshots
		total.Messages += removed.Messages
		total.Calls += removed.Calls
		total.Grants += removed.Grants
	}
	if total != (store.Cleared{}) {
		logger.Info("match that ended long ago cleared", "commands", total.Commands, "state_hashes", total.Hashes,
			"snapshots", total.Snapshots, "chat_messages", total.Messages, "agent_calls", total.Calls, "agent_grants", total.Grants)
	}
}

// pruneCalls removes what agents did long ago in matches that still go on.
func (h *Host) pruneCalls(ctx context.Context) {
	total := 0
	for ctx.Err() == nil {
		removed, err := h.pruneSomeCalls(ctx)
		if err != nil && ctx.Err() == nil {
			h.config.Logger.Warn("old calls of agents not removed", "error", err)
		}
		if total += removed; err != nil || removed == 0 {
			break
		}
	}
	if total > 0 {
		h.config.Logger.Info("old calls of agents removed", "agent_calls", total)
	}
}

func (h *Host) pruneSomeCalls(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, clearTimeout)
	defer cancel()
	return h.config.Store.PruneAgentCalls(ctx)
}

func (h *Host) clearSome(ctx context.Context, id store.MatchID) (store.Cleared, error) {
	ctx, cancel := context.WithTimeout(ctx, clearTimeout)
	defer cancel()
	return h.config.Store.ClearMatch(ctx, id)
}
