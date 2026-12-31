package store

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatMessage is a message between the players of a match. Its text is what a player wrote, so never trust it, and
// never log it.
type ChatMessage struct {
	Sender int // The number of a seat.
	// Author is the account that wrote it, or empty if that is deleted. Another one may have the seat now. No player may learn it.
	Author UserID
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
	return s.saveChat(ctx, match, user, nil, recipient, body)
}

// AgentMessage says that an agent writes a message for its player.
type AgentMessage struct {
	Right AgentRight
	// ID is what the agent chose, so that it can repeat a call.
	ID CommandID
}

var (
	// ErrNotGranted reports an agent whose grant does not count any more.
	ErrNotGranted = errors.New("the grant of the agent does not count any more")
	// ErrSaidOther reports an ID with which the player's agent has written something else. Nothing is stored.
	ErrSaidOther = errors.New("the ID belongs to another message")
	// ErrSaid reports an ID with which it has written the same. Nothing more is stored.
	ErrSaid = errors.New("the message is stored already")
)

// SaveAgentChat is SaveChat for a message that an agent of the player writes. Nobody who reads the chat learns that. It asks for the
// grant in the same statement as SaveCommands does. Besides the errors of SaveChat it returns those above.
func (s *Store) SaveAgentChat(
	ctx context.Context, match MatchID, user UserID, from AgentMessage, recipient int, body string,
) (ChatMessage, UserID, error) {
	return s.saveChat(ctx, match, user, &from, recipient, body)
}

// writtenBefore returns nil unless the player has a message with the ID.
func (s *Store) writtenBefore(ctx context.Context, match MatchID, user UserID, id CommandID, recipient int, body string) error {
	var same bool
	err := s.pool.QueryRow(ctx, `
		SELECT coalesce(recipient_seat, 0) = $4 AND body = $5 FROM chat_messages
		WHERE match_id = $1 AND sender_user_id = $2 AND client_message_id = $3`, match, user, id.String(), recipient, body).Scan(&same)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return wrap("find chat message", err)
	case same:
		return ErrSaid
	}
	return ErrSaidOther
}

func (s *Store) saveChat(
	ctx context.Context, match MatchID, user UserID, agent *AgentMessage, recipient int, body string,
) (ChatMessage, UserID, error) {
	var id, grant *string
	scopes := []string{}
	if agent != nil {
		if err := s.writtenBefore(ctx, match, user, agent.ID, recipient, body); err != nil {
			return ChatMessage{}, "", err
		}
		text := agent.ID.String()
		id, grant, scopes = &text, &agent.Right.Grant, agent.Right.Scopes
	}
	m := ChatMessage{Author: user, Recipient: recipient, Body: body}
	var reader UserID
	var muted bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM sanctions x WHERE x.user_id = $1 AND x.kind = 'chat_mute' AND `+isInForce+`)`, user).Scan(&muted); err != nil {
		return ChatMessage{}, "", wrap("save chat message", err)
	}
	if muted {
		return ChatMessage{}, "", ErrMuted
	}
	granted := false
	var sender *int
	var sentAt *time.Time
	var to *string
	err := s.pool.QueryRow(ctx, `
		WITH granted AS (
			SELECT g.id FROM agent_grants g JOIN matches m ON m.id = g.match_id
				JOIN match_seats s ON s.match_id = m.id AND s.user_id = g.user_id
			WHERE g.id::text = $6 AND g.match_id = $1 AND g.user_id = $2 AND g.scopes @> $7 AND `+agentMayPlay+` FOR SHARE OF g
		), saved AS (
		INSERT INTO chat_messages (match_id, sender_seat, sender_user_id, recipient_seat, recipient_user_id, body, client_message_id)
		SELECT m.id, s.seat_no, s.user_id, r.seat_no, CASE WHEN r.controller = 'human' THEN r.user_id END, $4, $5
		FROM matches m
		JOIN match_seats s ON s.match_id = m.id AND s.user_id = $2 AND s.controller = 'human' AND s.eliminated_tick IS NULL
		LEFT JOIN match_seats r ON r.match_id = m.id AND r.seat_no = $3 AND r.seat_no <> s.seat_no
			AND r.eliminated_tick IS NULL
		WHERE m.id = $1 AND m.status = 'running' AND ($3 = 0 OR r.seat_no IS NOT NULL)
			AND ($6::text IS NULL OR EXISTS (SELECT FROM granted))
		ON CONFLICT (match_id, sender_user_id, client_message_id) WHERE client_message_id IS NOT NULL DO NOTHING
		RETURNING sender_seat, created_at, coalesce(recipient_user_id::text, '') AS reader)
		SELECT $6::text IS NULL OR EXISTS (SELECT FROM granted), x.sender_seat, x.created_at, x.reader
		FROM (SELECT) one LEFT JOIN saved x ON true`,
		match, user, recipient, body, id, grant, scopes).Scan(&granted, &sender, &sentAt, &to)
	switch {
	case err != nil:
		return ChatMessage{}, "", wrap("save chat message", err)
	case !granted:
		return ChatMessage{}, "", ErrNotGranted
	case sender == nil && agent != nil: // Perhaps two calls with the same ID came at once.
		return ChatMessage{}, "", cmp.Or(s.writtenBefore(ctx, match, user, agent.ID, recipient, body), ErrNotFound)
	case sender == nil:
		return ChatMessage{}, "", ErrNotFound
	}
	m.Sender, m.SentAt, reader = *sender, *sentAt, UserID(*to)
	return m, reader, nil
}

// Chat returns the newest messages that a player may read in a match, up to a number, and the seats that the player
// has muted. A private message is only for the two accounts that had the seats when it was sent, as long as they have
// them. It is empty for a player without a seat.
func (s *Store) Chat(ctx context.Context, match MatchID, user UserID, most int) (Chat, error) {
	var chat Chat
	rows, _ := s.pool.Query(ctx, `
		SELECT sender_seat, coalesce(sender_user_id::text, ''), coalesce(recipient_seat, 0), body, created_at FROM (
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
