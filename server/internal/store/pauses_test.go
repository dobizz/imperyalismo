package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func pauseAt(tick int64) store.Pause {
	return store.Pause{Tick: tick, Details: json.RawMessage(`{"found": 1}`)}
}

func TestPauseAndResume(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	want := func(status string, tick int64, pauses int) {
		t.Helper()
		m, err := s.MatchToRun(t.Context(), lease.Match)
		if err != nil || m.Status != status || m.CurrentTick != tick {
			t.Errorf("%s at tick %d, %v, want %s at %d", m.Status, m.CurrentTick, err, status, tick)
		}
		if list, err := s.OpenPauses(t.Context()); err != nil || len(list) != pauses {
			t.Errorf("open pauses %+v, %v, want %d", list, err, pauses)
		}
	}
	if err := s.PauseMatch(t.Context(), lease, pauseAt(600)); err != nil { // It has not begun, so there is nothing to pause.
		t.Fatal(err)
	}
	want(store.StatusStarting, 0, 0)
	if err := s.BeginMatch(t.Context(), lease, snapshotAt(0)); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "resume a running match", s.ResumeMatch(t.Context(), lease.Match), store.ErrNotPaused)
	for range 2 { // The answer to the first may have got lost.
		if err := s.PauseMatch(t.Context(), lease, pauseAt(600)); err != nil {
			t.Fatal(err)
		}
	}
	want(store.StatusPaused, 599, 1)
	list, _ := s.OpenPauses(t.Context())
	if p := list[0]; p.Match != lease.Match || p.Tick != 600 || string(p.Details) != `{"found": 1}` || p.At.IsZero() {
		t.Errorf("pause = %+v", p)
	}
	expire(t, pool)
	if got := claim(t, s, "second"); len(got) != 0 {
		t.Errorf("a server took a paused match: %+v", got)
	}

	wantErr(t, "resume an unknown match", s.ResumeMatch(t.Context(), store.MatchID(unknownUser)), store.ErrNotPaused)
	if err := s.ResumeMatch(t.Context(), lease.Match); err != nil {
		t.Fatal(err)
	}
	want(store.StatusRunning, 599, 0)
	// What was refused above left no event, and the event has nothing of the secret details.
	var events string
	if err := pool.QueryRow(t.Context(), `
		SELECT string_agg(concat_ws(' ', action, target, actor_id IS NULL, details), ', ') FROM audit_events`).Scan(&events); err != nil ||
		events != `match.resume none t {"tick": 600, "match": "`+string(lease.Match)+`"}` {
		t.Errorf("audit trail: %s, %v", events, err)
	}
	got := claim(t, s, "second")
	if len(got) != 1 {
		t.Fatalf("claimed %+v", got)
	}
	wantErr(t, "the old owner", s.PauseMatch(t.Context(), lease, pauseAt(900)), store.ErrLeaseLost)
	if err := s.PauseMatch(t.Context(), got[0], pauseAt(300)); err != nil { // Again, and it had been further before.
		t.Fatal(err)
	}
	want(store.StatusPaused, 599, 1)
	if n := count(t, pool, "match_pauses"); n != 2 {
		t.Errorf("%d pauses on record, want 2", n)
	}
}

func TestPausesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	s, _, lease := started(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, open := s.OpenPauses(ctx)
	for name, err := range map[string]error{
		"pause": s.PauseMatch(ctx, lease, pauseAt(1)), "open": open, "resume": s.ResumeMatch(ctx, lease.Match),
	} {
		if err == nil || errors.Is(err, store.ErrLeaseLost) || errors.Is(err, store.ErrNotPaused) {
			t.Errorf("%s: error = %v, want a database error", name, err)
		}
	}
}
