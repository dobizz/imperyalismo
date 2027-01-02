package match

import (
	"context"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// suspendedRunbook is where an operator reads what to do about matches that are suspended.
const suspendedRunbook = "docs/runbooks/suspended-match.md"

// notice marks the matches that nobody runs and that this server cannot run either, because they began with other rules or game
// data, and tells the operator of those that are suspended. A server with their rules can still take them at any time.
func (h *Host) notice(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, claimTimeout)
	defer cancel()
	if err := h.config.Store.MarkUnfit(ctx, h.config.Rules.id()); err != nil {
		return err
	}
	all, err := h.config.Store.SuspendedMatches(ctx)
	if err != nil {
		return err
	}
	h.tell(slices.DeleteFunc(all, func(m store.SuspendedMatch) bool { return h.config.Rules.fits(m.Needs) }))
	return nil
}

// tell updates the metric, and logs only what has changed since the last time. Only Run calls it, so it needs no lock.
func (h *Host) tell(suspended []store.SuspendedMatch) {
	h.config.Metrics.Suspended(len(suspended))
	before := h.suspended
	h.suspended = make(map[store.MatchID]bool, len(suspended))
	var added, needs []string
	for _, m := range suspended {
		h.suspended[m.ID] = true
		if before[m.ID] {
			continue
		}
		added = append(added, string(m.ID))
		if name := rulesName(m.Needs); !slices.Contains(needs, name) {
			needs = append(needs, name)
		}
	}
	if len(added) > 0 {
		h.config.Logger.Warn("matches are suspended, because they began with other rules or game data than this program has",
			"suspended", len(suspended), "new", added, "need", needs, "this_program_has", rulesName(h.config.Rules.id()), "see", suspendedRunbook)
	} else if len(suspended) < len(before) {
		h.config.Logger.Info("fewer matches are suspended", "suspended", len(suspended))
	}
}

func rulesName(r store.Ruleset) string {
	return fmt.Sprintf("rules %s with content %x", r.Version, r.ContentHash)
}
