package store

import (
	"context"
	"encoding/hex"
	"fmt"
)

// Source is how a command reached the server.
type Source string

// The sources.
const (
	SourceWeb    Source = "web"
	SourceMCP    Source = "mcp"
	SourceBot    Source = "bot"
	SourceSystem Source = "system"
)

// CommandID is the UUID that a client chose for a command.
type CommandID [16]byte

// String returns the ID as PostgreSQL and the clients write it.
func (id CommandID) String() string {
	s := hex.EncodeToString(id[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", s[:8], s[8:12], s[12:16], s[16:20], s[20:])
}

// Command is an entry of the command log. See kernel.Command.
type Command struct {
	Sequence int64
	Tick     int64
	Seat     int
	Source   Source
	ID       CommandID
	Payload  []byte
}

// SaveCommands adds commands to the log of a match, all in one statement, and returns the sequences of
// those that are in it now. It leaves out a command of a seat that nobody has, and one whose ID the seat
// has used before. It returns ErrLeaseLost if the lease is.
//
// Saving a command again moves it to its new tick, if that is later. A write that failed can therefore be
// repeated, even if it went through after all or still does.
func (s *Store) SaveCommands(ctx context.Context, lease Lease, commands []Command) (saved []int64, err error) {
	sequences, ticks, seats := make([]int64, len(commands)), make([]int64, len(commands)), make([]int, len(commands))
	sources, ids, payloads := make([]string, len(commands)), make([]string, len(commands)), make([][]byte, len(commands))
	for i, c := range commands {
		sequences[i], ticks[i], seats[i], sources[i], ids[i] = c.Sequence, c.Tick, c.Seat, string(c.Source), c.ID.String()
		payloads[i] = append([]byte{}, c.Payload...) // Nil would be NULL.
	}
	held := false
	err = s.pool.QueryRow(ctx, heldLease+`, saved AS (
			INSERT INTO match_commands AS old
				(match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version)
			SELECT m.id, c.seq, c.tick, c.seat_no, c.source, c.id, c.payload, m.ruleset_version
			FROM lease JOIN matches m ON m.id = lease.match_id,
				unnest($3::bigint[], $4::bigint[], $5::smallint[], $6::text[], $7::uuid[], $8::bytea[])
					AS c (seq, tick, seat_no, source, id, payload)
			WHERE EXISTS (SELECT FROM match_seats s WHERE s.match_id = m.id AND s.seat_no = c.seat_no)
				AND NOT EXISTS (
					SELECT FROM match_commands o
					WHERE o.match_id = m.id AND o.seat_no = c.seat_no AND o.client_command_id = c.id AND o.seq <> c.seq)
			ON CONFLICT (match_id, seq) DO UPDATE SET tick = greatest(old.tick, excluded.tick)
			RETURNING seq
		)
		SELECT EXISTS (SELECT FROM lease), coalesce(array_agg(seq ORDER BY seq), '{}') FROM saved`,
		lease.Match, lease.Token, sequences, ticks, seats, sources, ids, payloads).Scan(&held, &saved)
	if err == nil && !held {
		return nil, ErrLeaseLost
	}
	return saved, wrap("save commands", err)
}
