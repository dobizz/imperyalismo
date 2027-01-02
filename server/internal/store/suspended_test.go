package store_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

var otherRules = []store.Ruleset{{Version: "8", ContentHash: []byte{2}}, {Version: "7", ContentHash: []byte{3}}}

func TestMatchesOfOtherRulesAreSuspended(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	mark := func(rules store.Ruleset) {
		t.Helper()
		if err := s.MarkUnfit(t.Context(), rules); err != nil {
			t.Fatal(err)
		}
	}
	marked := func(want bool) {
		t.Helper()
		if got := count(t, pool, "matches WHERE suspended_since IS NOT NULL") == 1; got != want {
			t.Errorf("marked: %v, want %v", got, want)
		}
	}
	suspended := func(want bool) {
		t.Helper()
		list, err := s.SuspendedMatches(t.Context())
		if err != nil || len(list) == 1 != want {
			t.Errorf("suspended %+v, %v, want one: %v", list, err, want)
		}
		if m, err := s.Match(t.Context(), lease.Match); err != nil || m.Suspended != want {
			t.Errorf("suspended: %v, %v, want %v", m.Suspended, err, want)
		}
	}
	const wait = "UPDATE matches SET suspended_since = suspended_since - interval '15 seconds'"

	if err := s.BeginMatch(t.Context(), lease, snapshotAt(0)); err != nil {
		t.Fatal(err)
	}
	mark(otherRules[0]) // A server runs it, whoever asks.
	marked(false)
	if err := s.RenewLease(t.Context(), lease, time.Hour, 900); err != nil {
		t.Fatal(err)
	}
	if err := s.ReleaseLease(t.Context(), lease); err != nil {
		t.Fatal(err)
	}
	mark(theRules) // This server could take it.
	marked(false)
	for _, rules := range otherRules {
		if got, err := s.ClaimMatches(t.Context(), "newer", rules, time.Hour, nil); err != nil || len(got) != 0 {
			t.Errorf("a server with %+v took %+v, %v", rules, got, err)
		}
		exec("UPDATE matches SET suspended_since = NULL")
		mark(rules)
		marked(true)
	}
	suspended(false) // Its server may be restarting, so nobody is told yet.
	exec(wait)
	suspended(true)
	mark(otherRules[0]) // Again, which must not begin the time anew.
	suspended(true)
	list, _ := s.SuspendedMatches(t.Context())
	if h := list[0]; h.ID != lease.Match || h.Status != store.StatusRunning || h.Tick != 900 || h.Needs.Version != "7" ||
		!slices.Equal(h.Needs.ContentHash, []byte{2}) || time.Since(h.Since) < 15*time.Second {
		t.Errorf("suspended = %+v", h)
	}

	// Nothing keeps a server that fits from taking it, and the next token shows that nobody else had it meanwhile.
	if got := claim(t, s, "old release"); !slices.Equal(got, []store.Lease{{Match: lease.Match, Token: 2}}) {
		t.Fatalf("claimed %+v", got)
	}
	marked(false)
	suspended(false)
	// A mark that came at the moment of the claim, or that an older server does not know, tells nobody anything.
	exec("UPDATE matches SET suspended_since = now() - interval '1 hour'")
	suspended(false)
	expire(t, pool)
	suspended(true)
	for _, status := range []string{"lobby", "paused", "finished", "cancelled"} {
		exec("UPDATE matches SET status = '" + status + "'")
		suspended(false)
		exec("UPDATE matches SET suspended_since = NULL")
		mark(otherRules[0])
		marked(false)
		exec("UPDATE matches SET suspended_since = now() - interval '1 hour'")
	}
	exec("UPDATE matches SET status = 'starting'")
	suspended(true)
}

func TestEndSuspendedMatch(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	end := func(id store.MatchID) error { return s.EndSuspendedMatch(t.Context(), id) }
	wantErr(t, "a match that runs", end(lease.Match), store.ErrNotSuspended)
	expire(t, pool)
	wantErr(t, "one that could run", end(lease.Match), store.ErrNotSuspended)
	wantErr(t, "one that does not exist", end(store.MatchID(unknownUser)), store.ErrNotSuspended)
	if _, err := pool.Exec(t.Context(), "UPDATE matches SET current_tick = 900, suspended_since = now() - interval '1 hour'"); err != nil {
		t.Fatal(err)
	}
	if err := end(lease.Match); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "a second time", end(lease.Match), store.ErrNotSuspended)
	m, err := s.Match(t.Context(), lease.Match)
	if err != nil || m.Status != store.StatusFinished || m.FinishedAt == nil || m.WinnerSeat != 0 || m.EndedBy != "" || m.Suspended {
		t.Errorf("match = %+v, %v", m, err)
	}
	if _, err := s.Results(t.Context(), lease.Match); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("results: %v", err)
	}
	expire(t, pool)
	if got := claim(t, s, "old release"); len(got) != 0 {
		t.Errorf("claimed %+v", got)
	}
	var events string
	if err := pool.QueryRow(t.Context(), `
		SELECT string_agg(concat_ws(' ', action, target, actor_id IS NULL, details), ', ') FROM audit_events`).Scan(&events); err != nil ||
		events != `match.end none t {"tick": 900, "match": "`+string(lease.Match)+`"}` {
		t.Errorf("audit trail: %s, %v", events, err)
	}
}

// Either the server that fits gets the match or the operator ends it, never both.
func TestEndingASuspendedMatchAgainstAServerThatTakesIt(t *testing.T) {
	t.Parallel()
	s, pool, _ := started(t)
	for range 20 {
		if _, err := pool.Exec(t.Context(), "UPDATE matches SET status = 'running', suspended_since = now() - interval '1 hour'"); err != nil {
			t.Fatal(err)
		}
		expire(t, pool)
		list, err := s.SuspendedMatches(t.Context())
		if err != nil || len(list) != 1 {
			t.Fatalf("suspended %+v, %v", list, err)
		}
		var taken []store.Lease
		var claimed, ended, marked error
		var all sync.WaitGroup
		all.Go(func() { taken, claimed = s.ClaimMatches(t.Context(), "old release", theRules, time.Hour, nil) })
		all.Go(func() { ended = s.EndSuspendedMatch(t.Context(), list[0].ID) })
		all.Go(func() { marked = s.MarkUnfit(t.Context(), otherRules[0]) })
		wait.Done(t, time.Minute, "all three", all.Wait)
		if claimed != nil || marked != nil || ended != nil && !errors.Is(ended, store.ErrNotSuspended) {
			t.Fatalf("claim: %v, mark: %v, end: %v", claimed, marked, ended)
		}
		if (len(taken) == 1) == (ended == nil) {
			t.Errorf("claimed %+v, and the end said %v", taken, ended)
		}
	}
}

func TestSuspendedMatchesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	s, _, lease := started(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, list := s.SuspendedMatches(ctx)
	for name, err := range map[string]error{"mark": s.MarkUnfit(ctx, theRules), "list": list, "end": s.EndSuspendedMatch(ctx, lease.Match)} {
		if err == nil || errors.Is(err, store.ErrNotSuspended) {
			t.Errorf("%s: error = %v, want a database error", name, err)
		}
	}
}
