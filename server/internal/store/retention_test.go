package store_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// logTables are those that ClearMatch empties, in the order of the fields of store.Cleared.
var logTables = []string{"match_commands", "match_state_hashes", "match_snapshots", "chat_messages", "agent_grants"}

// played returns a match with something in every table that names a match. Its status is finished, and it ended some days ago.
func (c *talking) played(name string, days int) store.MatchID {
	c.Helper()
	id := createMatch(c.T, c.store, newMatch(c.alice))
	c.exec("UPDATE matches SET name = $2, status = 'finished', finished_at = now() - $3 * interval '1 day', finished_tick = 900, ended_by = 'time' WHERE id = $1", id, name, days)
	c.exec("UPDATE match_seats SET nation_key = 'nation ' || seat_no, last_seen_tick = 5 WHERE match_id = $1", id)
	c.fill(id, 3)
	c.exec("INSERT INTO chat_mutes VALUES ($1, $2, 2)", id, c.alice)
	c.exec("INSERT INTO match_departures (match_id, user_id, left_tick) VALUES ($1, $2, 1)", id, c.bob)
	c.exec("INSERT INTO agent_grants (user_id, match_id, client_id, scopes) VALUES ($1, $2, 'agent', '{game:read}')", c.alice, id)
	c.exec("INSERT INTO agent_grant_events (grant_id, action, scopes) SELECT id, 'granted', scopes FROM agent_grants WHERE match_id = $1", id)
	c.exec("INSERT INTO agent_requests (grant_id, client_command_id, payload, shown, expires_at) SELECT id, id, '', '{}', now() FROM agent_grants WHERE match_id = $1", id)
	c.exec("INSERT INTO agent_calls (grant_id, tool, outcome, created_at, last_at) SELECT id, 'get_grant', 'answered', now(), now() FROM agent_grants, generate_series(1, 2) WHERE match_id = $1", id)
	c.exec("INSERT INTO alert_marks (user_id, match_id, tick) VALUES ($1, $2, 5)", c.alice, id)
	c.exec("INSERT INTO match_leases VALUES ($1, 'somebody', 4, now())", id)
	c.exec("INSERT INTO match_pauses (match_id, tick, details, resumed_at) VALUES ($1, 600, '{}', now())", id)
	c.exec("INSERT INTO match_results SELECT match_id, seat_no, seat_no, 1, 2, 3 FROM match_seats WHERE match_id = $1", id)
	c.exec("INSERT INTO match_inspections (match_id, user_id) VALUES ($1, $2)", id, c.dora)
	c.exec("INSERT INTO match_events VALUES ($1, 1, 5, 'embargo', 1, 2, NULL)", id)
	c.exec("INSERT INTO match_daily_scores VALUES ($1, 1, 5, 6)", id)
	c.exec("INSERT INTO cheat_signals (user_id, match_id, kind, weight, evidence) VALUES ($1, $2, 'no_rest', 40, '{}')", c.alice, id)
	c.exec("INSERT INTO player_reports (reported_id, match_id, reason, status) VALUES ($1, $2, 'name', 'actioned')", c.alice, id)
	return id
}

// fill gives a match some commands, hashes, snapshots and messages.
func (c *talking) fill(id store.MatchID, rows int) {
	c.Helper()
	c.exec(`INSERT INTO match_commands (match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version)
		SELECT $1, n, n, 1, 'web', gen_random_uuid(), '', '7' FROM generate_series(1, $2::integer) AS n`, id, rows)
	c.exec("INSERT INTO match_state_hashes SELECT $1, n, n, '7', 'x' FROM generate_series(1, $2::integer) AS n", id, rows)
	c.exec(`INSERT INTO match_snapshots (match_id, tick, last_seq, ruleset_version, state_hash, state)
		SELECT $1, n, n, '7', 'x', 'x' FROM generate_series(1, $2::integer) AS n`, id, rows)
	c.exec(`INSERT INTO chat_messages (match_id, sender_seat, sender_user_id, body)
		SELECT $1, 1, $3, 'hello' FROM generate_series(1, $2::integer)`, id, rows, c.alice)
}

// rows returns how many rows a match has in each table that names one, and what is in matches.
func (c *talking) rows(id store.MatchID) map[string]string {
	c.Helper()
	query, err := c.pool.Query(c.Context(), `
		SELECT table_name FROM information_schema.columns WHERE table_schema = 'public' AND column_name = 'match_id'`)
	if err != nil {
		c.Fatal(err)
	}
	tables, err := pgx.CollectRows(query, pgx.RowTo[string])
	if err != nil || len(tables) < 12 {
		c.Fatalf("tables %v, %v", tables, err)
	}
	found := map[string]string{}
	read := func(table, where string) {
		var content string
		if err := c.pool.QueryRow(c.Context(), fmt.Sprintf(
			"SELECT coalesce(string_agg((to_jsonb(t) - 'cleared_at')::text, '\n' ORDER BY t::text), '') FROM %s t WHERE %s = $1", table, where), id).Scan(&content); err != nil {
			c.Fatal(err)
		}
		found[table] = content
	}
	read("matches", "id")
	for _, table := range tables {
		read(table, "match_id")
	}
	return found
}

func (c *talking) clear(id store.MatchID, want store.Cleared) {
	c.Helper()
	if got, err := c.store.ClearMatch(c.Context(), id); err != nil || got != want {
		c.Errorf("cleared %+v, %v, want %+v", got, err, want)
	}
}

func (c *talking) wantExpired(want ...store.MatchID) {
	c.Helper()
	if got, err := c.store.ExpiredMatches(c.Context()); err != nil || !slices.Equal(got, want) {
		c.Errorf("expired are %v, %v, want %v", got, err, want)
	}
}

// This is the check of issue #75: exactly the data that the design names goes, and only from matches that ended long ago.
func TestClearMatch(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	old, older := c.played("91 days", 91), c.played("100 days, without an end", 100)
	c.exec("UPDATE matches SET duration_days = NULL, end_tick = NULL WHERE id = $1", older)
	kept := map[string]store.MatchID{"89 days": c.played("89 days", 89), "no time of its end": c.played("no time", 91)}
	c.exec("UPDATE matches SET finished_at = NULL WHERE id = $1", kept["no time of its end"])
	for _, status := range []string{"lobby", "starting", "running", "paused", "cancelled"} { // Even if the time is wrong.
		id := c.played(status, 91)
		c.exec("UPDATE matches SET status = $2, finished_tick = NULL, ended_by = NULL WHERE id = $1", id, status)
		c.exec("UPDATE match_commands SET received_at = now() - interval '200 days' WHERE match_id = $1", id)
		kept[status] = id
	}
	before := map[string]map[string]string{}
	for name, id := range kept {
		before[name] = c.rows(id)
	}
	was := c.rows(old)
	for table, content := range was {
		if content == "" && table != "socket_tickets" {
			t.Errorf("the test has nothing in %s", table)
		}
	}

	c.wantExpired(older, old)
	c.clear(old, store.Cleared{Snapshots: 3, Messages: 3, Calls: 2})
	c.clear(old, store.Cleared{Commands: 3, Hashes: 3, Grants: 1})
	c.wantExpired(older, old) // It is not known yet that nothing is left.
	c.clear(old, store.Cleared{})
	c.wantExpired(older)
	c.clear(old, store.Cleared{})
	for _, want := range []store.Cleared{{Snapshots: 3, Messages: 3, Calls: 2}, {Commands: 3, Hashes: 3, Grants: 1}, {}} {
		c.clear(older, want)
	}
	c.wantExpired()

	for table, content := range c.rows(old) {
		if gone := slices.Contains(logTables, table); gone && content != "" || !gone && content != was[table] {
			t.Errorf("%s has\n%s\nand had\n%s", table, content, was[table])
		}
	}
	for name, id := range kept {
		c.clear(id, store.Cleared{})
		for table, content := range c.rows(id) {
			if content != before[name][table] {
				t.Errorf("%s: %s has\n%s\nand had\n%s", name, table, content, before[name][table])
			}
		}
	}
	if r, err := c.store.Results(t.Context(), old); err != nil || len(r.Ranking) == 0 || len(r.Events) != 1 || len(r.Days) != 1 {
		t.Errorf("results %+v, %v", r, err)
	}
	c.clear(store.MatchID(unknownUser), store.Cleared{})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.store.ClearMatch(ctx, old)
	wantErr(t, "cancelled", err, context.Canceled)
	_, err = c.store.ExpiredMatches(ctx)
	wantErr(t, "cancelled", err, context.Canceled)
}

// The rest of the log stays as long as there is a snapshot, so that a verification never takes half a log for an altered one.
func TestClearMatchInParts(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	id := c.played("large", 91)
	c.exec("DELETE FROM match_commands")
	c.exec("DELETE FROM match_state_hashes")
	c.exec("DELETE FROM match_snapshots")
	c.exec("DELETE FROM chat_messages")
	c.fill(id, 5001)
	c.exec("DELETE FROM match_snapshots WHERE tick > 25")
	c.clear(id, store.Cleared{Snapshots: 20, Messages: 5000, Calls: 2})
	var oldest int64
	if err := c.pool.QueryRow(t.Context(), "SELECT min(tick) FROM match_snapshots").Scan(&oldest); err != nil || oldest != 21 {
		t.Errorf("the oldest snapshot is at tick %d, %v", oldest, err)
	}
	c.clear(id, store.Cleared{Snapshots: 5, Messages: 1, Grants: 1})
	c.clear(id, store.Cleared{Commands: 5000, Hashes: 5000})
	c.clear(id, store.Cleared{Commands: 1, Hashes: 1})
	c.wantExpired(id)
	c.clear(id, store.Cleared{})
	c.wantExpired()
}

// An open report keeps the log, but not the chat. Once no report is open, the log goes too.
func TestClearMatchWithAReport(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	id := c.played("reported", 91)
	c.exec("INSERT INTO player_reports (reporter_id, reported_id, match_id, reason) VALUES ($1, $2, $3, 'cheating'), ($1, $2, $3, 'other')", c.bob, c.alice, id)
	c.exec("UPDATE player_reports SET status = 'dismissed' WHERE reason = 'other'")
	other := c.played("another", 91) // A report about one match does not hold another one.
	c.clear(other, store.Cleared{Snapshots: 3, Messages: 3, Calls: 2})
	c.exec("DELETE FROM matches WHERE id = $1", other)
	for _, want := range []store.Cleared{{Messages: 3, Calls: 2}, {Grants: 1}, {}} {
		if got, err := c.store.ClearMatch(t.Context(), id); err != nil || got != want {
			t.Errorf("cleared %+v, %v, want %+v", got, err, want)
		}
	}
	for _, table := range []string{"agent_grant_events", "agent_requests", "agent_calls"} {
		if n := count(t, c.pool, table); n != 0 {
			t.Errorf("%d rows are left in %s", n, table)
		}
	}
	for _, table := range logTables[:3] {
		if n := count(t, c.pool, table); n != 3 {
			t.Errorf("%d rows are left in %s, want 3", n, table)
		}
	}
	c.wantExpired(id)
	c.exec("UPDATE player_reports SET status = 'actioned' WHERE status = 'open'")
	c.clear(id, store.Cleared{Snapshots: 3})
	c.clear(id, store.Cleared{Commands: 3, Hashes: 3})
}

func TestClearMatchOnSeveralServers(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	id, other := c.played("one", 92), c.played("another", 91)
	c.exec("DELETE FROM match_commands")
	c.exec("DELETE FROM match_state_hashes")
	c.exec("DELETE FROM match_snapshots")
	c.exec("DELETE FROM chat_messages")
	c.fill(id, 12_000)

	// One that comes second does not wait, and does nothing.
	tx, err := c.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT FROM matches WHERE id = $1 FOR NO KEY UPDATE", id); err != nil {
		t.Fatal(err)
	}
	c.clear(id, store.Cleared{})
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Nor does it wait for a message that the deletion of an account is changing. The match is not done without it.
	if tx, err = c.pool.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "UPDATE chat_messages SET sender_user_id = NULL WHERE id = (SELECT min(id::text)::uuid FROM chat_messages)"); err != nil {
		t.Fatal(err)
	}
	c.exec("DELETE FROM match_snapshots WHERE tick > 20")
	c.clear(id, store.Cleared{Snapshots: 20, Messages: 5000, Calls: 2})
	for range 5 {
		if _, err := c.store.ClearMatch(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, c.pool, "chat_messages"); n != 1 {
		t.Errorf("%d messages are left, want the one that is locked", n)
	}
	c.wantExpired(id, other)
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}

	// All at once, they remove each row once.
	c.fill(id, 12_000)
	c.exec("DELETE FROM match_snapshots WHERE tick > 70")
	var mu sync.Mutex
	var total store.Cleared
	var servers sync.WaitGroup
	for range 4 {
		servers.Go(func() {
			for {
				expired, err := c.store.ExpiredMatches(t.Context())
				if err != nil {
					t.Error(err)
				}
				if err != nil || !slices.Contains(expired, id) {
					return
				}
				removed, err := c.store.ClearMatch(t.Context(), id)
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				total.Commands += removed.Commands
				total.Hashes += removed.Hashes
				total.Snapshots += removed.Snapshots
				total.Messages += removed.Messages
				mu.Unlock()
			}
		})
	}
	wait.Done(t, 5*time.Minute, "the servers to clear the match", servers.Wait)
	if want := (store.Cleared{Commands: 12_000, Hashes: 12_000, Snapshots: 70, Messages: 12_001}); total != want {
		t.Errorf("cleared %+v, want %+v", total, want)
	}
	c.wantExpired(other)
}
