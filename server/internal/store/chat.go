package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatMessage is a message between the players of a match. Its text is what a player wrote, so never trust it, and
// never log it.
type ChatMessage struct {
	Sender int // The number of a seat.
	// Recipient is the number of a seat, or 0 for everyone.
	Recipient int
	Body      string
	SentAt    time.Time
}

// Chat is what one player may read of the chat of a match.
type Chat struct {
	// Messages are the newest ones, oldest first. Those of muted seats are not among them.
	Messages []ChatMessage
	// Muted are the seats that the player has muted, in order.
	Muted []int
}

// SaveChat stores a message of a player to a seat, or to everyone if recipient is 0. It also returns which account
// may read a private message: that of the player in the seat now, or none if a bot has it. It returns ErrNotFound if
// the match is not running, the player controls no seat in it, or there is no such other seat. A seat whose nation has
// lost counts as none. It returns ErrMuted if a moderator has forbidden the player to write.
func (s *Store) SaveChat(ctx context.Context, match MatchID, user UserID, recipient int, body string) (ChatMessage, UserID, error) {
	m := ChatMessage{Recipient: recipient, Body: body}
	var reader UserID
	var muted bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM sanctions x WHERE x.user_id = $1 AND x.kind = 'chat_mute' AND `+isInForce+`)`, user).Scan(&muted); err != nil {
		return ChatMessage{}, "", wrap("save chat message", err)
	}
	if muted {
		return ChatMessage{}, "", ErrMuted
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO chat_messages (match_id, sender_seat, sender_user_id, recipient_seat, recipient_user_id, body)
		SELECT m.id, s.seat_no, s.user_id, r.seat_no, CASE WHEN r.controller = 'human' THEN r.user_id END, $4
		FROM matches m
		JOIN match_seats s ON s.match_id = m.id AND s.user_id = $2 AND s.controller = 'human' AND s.eliminated_tick IS NULL
		LEFT JOIN match_seats r ON r.match_id = m.id AND r.seat_no = $3 AND r.seat_no <> s.seat_no
			AND r.eliminated_tick IS NULL
		WHERE m.id = $1 AND m.status = 'running' AND ($3 = 0 OR r.seat_no IS NOT NULL)
		RETURNING sender_seat, created_at, coalesce(recipient_user_id::text, '')`,
		match, user, recipient, body).Scan(&m.Sender, &m.SentAt, &reader)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatMessage{}, "", ErrNotFound
	}
	return m, reader, wrap("save chat message", err)
}

// Chat returns the newest messages that a player may read in a match, up to a number, and the seats that the player
// has muted. A private message is only for the two accounts that had the seats when it was sent, as long as they have
// them. It is empty for a player without a seat.
func (s *Store) Chat(ctx context.Context, match MatchID, user UserID, most int) (Chat, error) {
	var chat Chat
	rows, _ := s.pool.Query(ctx, `
		SELECT sender_seat, coalesce(recipient_seat, 0), body, created_at FROM (
			SELECT c.* FROM chat_messages c
			JOIN match_seats s ON s.match_id = c.match_id AND s.user_id = $2 AND s.controller = 'human'
			WHERE c.match_id = $1 AND (c.recipient_seat IS NULL
				OR c.recipient_seat = s.seat_no AND c.recipient_user_id = s.user_id
				OR c.sender_seat = s.seat_no AND c.sender_user_id = s.user_id)
				AND NOT EXISTS (SELECT FROM chat_mutes q
					WHERE q.match_id = c.match_id AND q.user_id = s.user_id AND q.muted_seat = c.sender_seat)
			ORDER BY c.id DESC LIMIT $3
		) newest ORDER BY id`, match, user, most)
	var err error
	if chat.Messages, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ChatMessage]); err != nil {
		return Chat{}, wrap("read chat", err)
	}
	rows, _ = s.pool.Query(ctx, `
		SELECT muted_seat FROM chat_mutes WHERE match_id = $1 AND user_id = $2 ORDER BY muted_seat`, match, user)
	chat.Muted, err = pgx.CollectRows(rows, pgx.RowTo[int])
	return chat, wrap("read chat mutes", err)
}

// MuteChat hides the messages of a seat from a player in one match, or shows them again. It returns ErrNotFound if the
// player controls no seat in the match, or there is no such other seat.
func (s *Store) MuteChat(ctx context.Context, match MatchID, user UserID, seat int, muted bool) error {
	var found bool
	err := s.pool.QueryRow(ctx, `
		WITH pair AS (
			SELECT s.match_id, s.user_id, o.seat_no
			FROM match_seats s JOIN match_seats o ON o.match_id = s.match_id AND o.seat_no <> s.seat_no
			WHERE s.match_id = $1 AND s.user_id = $2 AND s.controller = 'human' AND o.seat_no = $3
		), added AS (
			INSERT INTO chat_mutes (match_id, user_id, muted_seat) SELECT * FROM pair WHERE $4
			ON CONFLICT DO NOTHING
		), removed AS (
			DELETE FROM chat_mutes q USING pair p
			WHERE NOT $4 AND q.match_id = p.match_id AND q.user_id = p.user_id AND q.muted_seat = p.seat_no
		)
		SELECT EXISTS (SELECT FROM pair)`, match, user, seat, muted).Scan(&found)
	if err == nil && !found {
		return ErrNotFound
	}
	return wrap("mute chat", err)
}
