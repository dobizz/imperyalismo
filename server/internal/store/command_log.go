package store

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"
)

const (
	// commandsKept is how long the commands of a match without an end stay in the log at least.
	commandsKept = 90 * 24 * time.Hour
	// pruneBatch is how many commands one statement removes at most. The statement holds up the renewal of the lease.
	pruneBatch = 5000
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

// PruneCommands removes some of the oldest commands of a match without an end, and returns how many. Call it again until
// there are none. It does nothing in a match with an end. It returns ErrLeaseLost if the lease is.
//
// A command goes once it was stored long enough ago and each of the newest snapshots includes it. A recovery that cannot use
// some of these still finds every command that it needs, as long as there are recentSnapshots of them. An older snapshot that
// lacks a removed command goes with it, in the same statement: a match that went on from there would silently be another one.
// So do the hashes from before the oldest snapshot that is left, because nothing can be replayed to them any more.
func (s *Store) PruneCommands(ctx context.Context, lease Lease) (removed int, err error) {
	held := false
	// Commands are stored in the order of their numbers, so the lowest are the oldest. The statement looks at no others: to
	// search the whole log for old ones would take long, and nearly always for nothing.
	err = s.pool.QueryRow(ctx, heldLease+`, recent AS (
			SELECT last_seq FROM match_snapshots WHERE match_id = $1 ORDER BY tick DESC LIMIT $3
		), lowest AS (
			SELECT seq, received_at FROM match_commands
			WHERE match_id = (SELECT match_id FROM lease JOIN matches ON id = match_id WHERE end_tick IS NULL)
				AND seq <= (SELECT min(last_seq) FROM recent HAVING count(*) = $3)
			ORDER BY seq LIMIT $4
		), removed AS (
			DELETE FROM match_commands c USING lowest o
			WHERE c.match_id = $1 AND c.seq = o.seq AND o.received_at < now() - $5::interval RETURNING c.seq
		), useless AS (
			DELETE FROM match_snapshots WHERE match_id = $1 AND last_seq < (SELECT max(seq) FROM removed)
		), unreachable AS (
			DELETE FROM match_state_hashes WHERE match_id = $1 AND tick < (
				SELECT min(tick) FROM match_snapshots WHERE match_id = $1 AND last_seq >= (SELECT max(seq) FROM removed))
		)
		SELECT EXISTS (SELECT FROM lease), (SELECT count(*) FROM removed)`,
		lease.Match, lease.Token, recentSnapshots, pruneBatch, commandsKept).Scan(&held, &removed)
	if err == nil && !held {
		return 0, ErrLeaseLost
	}
	return removed, wrap("prune commands", err)
}
