package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// SocketTicket says what a ticket for a game socket was issued for.
type SocketTicket struct {
	User  UserID
	Match MatchID
	// Session is the hash of the token of the session that asked for the ticket.
	Session []byte
}

// IssueTicket stores a ticket for a match that works once within the given time. Pass the hash of the
// ticket, never the ticket. The clock is that of the database, because another server may redeem it. It
// also removes tickets that have expired.
func (s *Store) IssueTicket(ctx context.Context, ticketHash, session []byte, match MatchID, lasts time.Duration) error {
	_, err := s.pool.Exec(ctx, `
		WITH expired AS (
			SELECT ticket_hash FROM socket_tickets WHERE expires_at <= now() FOR UPDATE SKIP LOCKED
		), removed AS (
			DELETE FROM socket_tickets t USING expired WHERE t.ticket_hash = expired.ticket_hash
		)
		INSERT INTO socket_tickets (ticket_hash, session_hash, match_id, expires_at)
		VALUES ($1, $2, $3, now() + $4::interval)`, ticketHash, session, match, lasts)
	return wrap("issue ticket", err)
}

// RedeemTicket uses a ticket up and returns what it was for. It returns ErrNotFound if the ticket is
// unknown, used or expired, its session has ended, or the account is not active. Of several calls with
// one ticket, only one succeeds, because deleting the row is what makes it valid.
func (s *Store) RedeemTicket(ctx context.Context, ticketHash []byte) (SocketTicket, error) {
	rows, _ := s.pool.Query(ctx, `
		WITH used AS (DELETE FROM socket_tickets WHERE ticket_hash = $1 RETURNING *)
		SELECT u.id, used.match_id, used.session_hash
		FROM used JOIN sessions s ON s.token_hash = used.session_hash JOIN users u ON u.id = s.user_id
		WHERE used.expires_at > now() AND s.revoked_at IS NULL AND s.expires_at > now() AND `+standing+` = $2`,
		ticketHash, StatusActive)
	ticket, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[SocketTicket])
	if errors.Is(err, pgx.ErrNoRows) {
		return SocketTicket{}, ErrNotFound
	}
	return ticket, wrap("redeem ticket", err)
}
