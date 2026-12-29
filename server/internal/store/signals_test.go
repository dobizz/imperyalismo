package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// signals returns what is stored, as text, in the order in which it is in the evidence.
func (c *talking) signals() []string {
	c.Helper()
	rows, _ := c.pool.Query(c.Context(), `
		SELECT concat_ws(' ', u.email, s.kind, s.weight, s.match_id IS NOT NULL, s.evidence) FROM cheat_signals s JOIN users u ON u.id = s.user_id
		ORDER BY s.evidence->'n'`)
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		c.Fatal(err)
	}
	return list
}

func TestSaveSignals(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	signal := func(user store.UserID, kind, evidence string) store.Signal {
		return store.Signal{User: user, Match: c.match, Kind: kind, Weight: 30, Evidence: json.RawMessage(evidence)}
	}
	save := func(list ...store.Signal) {
		t.Helper()
		if err := c.store.SaveSignals(t.Context(), list); err != nil {
			t.Fatal(err)
		}
	}
	want := func(list ...string) {
		t.Helper()
		if got := c.signals(); !slices.Equal(got, list) {
			t.Errorf("signals:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(list, "\n"))
		}
	}
	save()
	first := []store.Signal{
		signal(c.alice, "no_rest", `{"n": 1}`), signal(c.alice, "no_rest", `{"n": 2}`), // The same twice.
		signal(c.alice, "constant_pace", `{"n": 3}`), signal(c.bob, "no_rest", `{"n": 4}`),
		signal(c.alice, "one_sided_trades", `{"n": 5, "partner_seat": 2}`), signal(c.alice, "one_sided_trades", `{"n": 6, "partner_seat": 3}`),
		signal(unknownUser, "no_rest", `{"n": 7}`), // An account that was deleted meanwhile does not stop the others.
	}
	save(first...)
	save(first...) // The answer to the first may have got lost.
	stored := []string{
		`alice@example.com no_rest 30 t {"n": 1}`, `alice@example.com constant_pace 30 t {"n": 3}`, `bob@example.com no_rest 30 t {"n": 4}`,
		`alice@example.com one_sided_trades 30 t {"n": 5, "partner_seat": 2}`, `alice@example.com one_sided_trades 30 t {"n": 6, "partner_seat": 3}`,
	}
	want(stored...)
	save(signal(c.alice, "no_rest", `{"n": 8}`))
	want(stored...)
	c.exec("UPDATE cheat_signals SET created_at = now() - interval '25 hours' WHERE kind = 'no_rest' AND user_id = $1", c.alice)
	save(signal(c.alice, "no_rest", `{"n": 8}`))
	want(append(slices.Clone(stored), `alice@example.com no_rest 30 t {"n": 8}`)...)

	// The signals go with the account, and stay without the match.
	if err := c.store.DeleteUser(t.Context(), c.alice); err != nil {
		t.Fatal(err)
	}
	want(stored[2])
	c.exec("DELETE FROM matches WHERE id = $1", c.match)
	want(`bob@example.com no_rest 30 f {"n": 4}`)

	bad := signal(c.bob, "no_rest", `{}`)
	bad.Weight = 101
	if err := c.store.SaveSignals(t.Context(), []store.Signal{bad}); err == nil {
		t.Error("a weight of 101 was stored")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	wantErr(t, "cancelled", c.store.SaveSignals(ctx, first), context.Canceled)
}

// Nobody learns from a download of the own data that there is a signal or a report.
func TestSignalsAreNotInTheExport(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	before, err := c.store.ExportUser(t.Context(), c.alice)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.store.SaveSignals(t.Context(), []store.Signal{{User: c.alice, Match: c.match, Kind: "no_rest", Weight: 1, Evidence: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	c.exec("INSERT INTO player_reports (reporter_id, reported_id, match_id, reason) VALUES ($1, $2, $3, 'abuse')", c.bob, c.alice, c.match)
	if after, err := c.store.ExportUser(t.Context(), c.alice); err != nil || string(after) != string(before) {
		t.Errorf("the export has changed to %s, %v", after, err)
	}
}

func TestRhythms(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.exec("UPDATE match_seats SET joined_at = now() - interval '10 days'")
	c.exec("UPDATE matches SET current_tick = 1000")
	for i, seconds := range []int{9 * 3600, 7200, 100, 90, 80, 69, 30, 0} { // Pauses of 10, 10, 11, 39 and 30 seconds.
		c.exec(`INSERT INTO match_commands (match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version, received_at)
			VALUES ($1, $2, 1, 1, 'web', uuidv7(), '', '1', now() - $3 * interval '1 second')`, c.match, i+1, seconds)
	}
	q := store.RhythmQuery{Window: 8 * time.Hour, Ticks: 900, LeastPause: 10 * time.Second, MostPause: time.Minute, Pauses: 100, Tolerance: 10}
	read := func() store.Rhythm {
		t.Helper()
		list, err := c.store.Rhythms(t.Context(), c.match, q)
		if err != nil || len(list) != 1 || list[0].User != c.alice || list[0].Seat != 1 {
			t.Fatalf("rhythms = %+v, %v", list, err)
		}
		return list[0]
	}
	near := func(got, want time.Duration) bool { return (got - want).Abs() < 2*time.Second }
	if r := read(); r.Commands != 7 || r.Pauses != 5 || r.Steady != 3 || !near(r.Median, 11*time.Second) || !near(r.Rest, 6*time.Hour) {
		t.Errorf("rhythm = %+v", r)
	}
	q.Pauses = 3 // Only the newest.
	if r := read(); r.Pauses != 3 || r.Steady != 1 || !near(r.Median, 30*time.Second) {
		t.Errorf("the last three: %+v", r)
	}
	// What the hashes say is older than the window is not read.
	c.exec("INSERT INTO match_state_hashes VALUES ($1, 90, 2, '1', 'x'), ($1, 101, 5, '1', 'x')", c.match)
	if r := read(); r.Commands != 6 {
		t.Errorf("after the hash: %+v", r)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.store.Rhythms(ctx, c.match, q); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if list, err := c.store.Rhythms(t.Context(), store.MatchID(unknownUser), q); err != nil || len(list) != 0 {
		t.Errorf("unknown match: %v, %v", list, err)
	}
}
