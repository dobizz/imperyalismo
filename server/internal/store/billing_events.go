package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// BillingEvent is a verified notification from a payment provider.
type BillingEvent struct {
	Provider string
	// ID is the provider's own ID of the notification. Copies share it.
	ID string `db:"event_id"`
	// Payload is JSON that says which payment changed. It holds nothing about the payer.
	Payload []byte
}

// SaveBillingEvent stores an event unless it is known, and reports whether it was already
// processed. If nobody finishes it, ClaimBillingEvents returns it from retryAt on.
func (s *Store) SaveBillingEvent(ctx context.Context, e BillingEvent, retryAt time.Time) (processed bool, err error) {
	// The update changes nothing. It makes the statement return the row that exists.
	err = s.pool.QueryRow(ctx, `
		INSERT INTO billing_events (provider, event_id, payload, next_attempt_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (provider, event_id) DO UPDATE SET event_id = excluded.event_id
		RETURNING processed_at IS NOT NULL`, e.Provider, e.ID, e.Payload, retryAt).Scan(&processed)
	return processed, wrap("save billing event", err)
}

// ClaimBillingEvents returns events that nobody finished and that are due, oldest first. Each call
// gets different ones: an event that stays unfinished is due again at retryAt.
func (s *Store) ClaimBillingEvents(ctx context.Context, providers []string, now, retryAt time.Time, limit int) ([]BillingEvent, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE billing_events e SET next_attempt_at = $3
		FROM (
			SELECT provider, event_id FROM billing_events
			WHERE processed_at IS NULL AND next_attempt_at <= $2 AND provider = ANY($1)
			ORDER BY next_attempt_at LIMIT $4
			FOR UPDATE SKIP LOCKED
		) due
		WHERE e.provider = due.provider AND e.event_id = due.event_id
		RETURNING e.provider, e.event_id, e.payload`, providers, now, retryAt, limit)
	if err != nil {
		return nil, wrap("claim billing events", err)
	}
	events, err := pgx.CollectRows(rows, pgx.RowToStructByName[BillingEvent])
	return events, wrap("claim billing events", err)
}

// FinishBillingEvent records that an event needs no more work.
func (s *Store) FinishBillingEvent(ctx context.Context, provider, id string, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE billing_events SET processed_at = $3
		WHERE provider = $1 AND event_id = $2 AND processed_at IS NULL`, provider, id, now)
	return wrap("finish billing event", err)
}
