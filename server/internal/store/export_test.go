package store

import "context"

// ClearHeldMatch is ClearMatch for a match with an open report.
func (s *Store) ClearHeldMatch(ctx context.Context, id MatchID) (Cleared, error) {
	return s.clearMatch(ctx, id, `true`)
}
