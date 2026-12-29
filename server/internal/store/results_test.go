package store_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// someResults are those of the match of newTalking, in which seat 2 loses in the last tick.
func someResults() store.Results {
	return store.Results{
		Tick: 900_000, EndedBy: store.EndedByTime, Winner: 3,
		Losers: []store.Elimination{
			{Seat: 1, Tick: 700, Route: store.EliminationDiplomatic}, {Seat: 2, Tick: 900_000, Route: store.EliminationMilitary},
		},
		Ranking: []store.Rank{
			{Seat: 3, Rank: 1, Economy: 1000, Diplomacy: 20, Military: 3}, {Seat: 4, Rank: 2, Economy: 7}, {Seat: 2, Rank: 3}, {Seat: 1, Rank: 4},
		},
		Events: []store.Event{
			{Tick: 700, Kind: store.EventAnnexation, Seat: 1, Other: 3},
			{Tick: 700, Kind: store.EventEmbargo, Seat: 4, Other: 3},
			{Tick: 800, Kind: store.EventClaim, Seat: 3, Other: 4, Province: "luzon"},
			{Tick: 801, Kind: store.EventCondemnation, Seat: 3, Other: 2},
		},
		Days: []store.DayScore{
			{Tick: 432_000, Seat: 1},
			{Tick: 432_000, Seat: 2, Total: 3000},
			{Tick: 432_000, Seat: 3, Total: 5},
			{Tick: 432_000, Seat: 4, Total: 6},
			{Tick: 900_000, Seat: 3, Total: 1023},
			{Tick: 900_000, Seat: 4, Total: 7},
		},
	}
}

func TestResults(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	lease := claim(t, c.store, "server")[0]
	if err := c.store.SaveEliminations(t.Context(), lease, someResults().Losers[:1]); err != nil {
		t.Fatal(err)
	}
	_, err := c.store.Results(t.Context(), c.match)
	wantErr(t, "a running match", err, store.ErrNotFound)
	_, err = c.store.Results(t.Context(), store.MatchID(unknownUser))
	wantErr(t, "no match", err, store.ErrNotFound)

	other := someResults()
	other.Tick, other.Winner, other.EndedBy, other.Events, other.Days = 950_000, 4, store.EndedByLastNation, nil, nil
	other.Losers = []store.Elimination{{Seat: 3, Tick: 5, Route: store.EliminationResigned}}
	for _, r := range []store.Results{someResults(), someResults(), other} { // The first one stays, whatever comes later.
		if err := c.store.FinishMatch(t.Context(), lease, r); err != nil {
			t.Fatal(err)
		}
		if got, err := c.store.Results(t.Context(), c.match); err != nil || !reflect.DeepEqual(got, someResults()) {
			t.Fatalf("results %+v, %v\nwant %+v", got, err, someResults())
		}
	}
	m, err := c.store.Match(t.Context(), c.match)
	if err != nil || m.Status != store.StatusFinished || m.WinnerSeat != 3 || m.EndedBy != store.EndedByTime ||
		m.Seats[1].Elimination != store.EliminationMilitary || m.Seats[2].Elimination != "" {
		t.Errorf("match %+v, %v", m, err)
	}
	var tick int64
	var at *time.Time
	if err := c.pool.QueryRow(t.Context(), "SELECT current_tick, finished_at FROM matches").Scan(&tick, &at); err != nil || tick != 900_000 || at == nil {
		t.Errorf("tick %d, finished at %v, %v", tick, at, err)
	}
	if err := c.store.ReleaseLease(t.Context(), lease); err != nil {
		t.Fatal(err)
	}
	if again := claim(t, c.store, "another"); len(again) != 0 {
		t.Errorf("claimed %+v", again)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = c.store.Results(ctx, c.match)
	wantErr(t, "cancelled", err, context.Canceled)
	_, err = c.store.FinishedMatches(ctx, c.alice, time.Time{})
	wantErr(t, "cancelled", err, context.Canceled)

	c.exec("DELETE FROM matches")
	for _, table := range []string{"match_results", "match_events", "match_daily_scores"} {
		if n := count(t, c.pool, table); n != 0 {
			t.Errorf("%s has %d rows of a deleted match", table, n)
		}
	}
}

func TestMatchWonByNobody(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	want := store.Results{Tick: 800, EndedBy: store.EndedByNobody}
	if err := c.store.FinishMatch(t.Context(), claim(t, c.store, "server")[0], want); err != nil {
		t.Fatal(err)
	}
	got, err := c.store.Results(t.Context(), c.match)
	if err != nil || got.Tick != 800 || got.EndedBy != store.EndedByNobody || got.Winner != 0 ||
		len(got.Losers)+len(got.Ranking)+len(got.Events)+len(got.Days) != 0 {
		t.Errorf("results %+v, %v", got, err)
	}
}

// If any part of the results cannot be stored, nothing is, and the match goes on.
func TestResultsAreStoredTogether(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*store.Results){
		"loser":   func(r *store.Results) { r.Losers[0].Route = "boredom" },
		"rank":    func(r *store.Results) { r.Ranking[3].Seat = 9 },
		"event":   func(r *store.Results) { r.Events[3].Kind = "treaty" },
		"day":     func(r *store.Results) { r.Days[5].Total = 3001 },
		"ending":  func(r *store.Results) { r.EndedBy = "accident" },
		"no tick": func(r *store.Results) { r.Tick = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newTalking(t)
			lease := claim(t, c.store, "server")[0]
			r := someResults()
			spoil(&r)
			if err := c.store.FinishMatch(t.Context(), lease, r); err == nil {
				t.Error("the results were stored")
			}
			m, err := c.store.Match(t.Context(), c.match)
			if err != nil || m.Status != store.StatusRunning || m.WinnerSeat != 0 || m.Seats[0].Elimination != "" {
				t.Errorf("match %+v, %v", m, err)
			}
			if n := count(t, c.pool, "match_results") + count(t, c.pool, "match_events") + count(t, c.pool, "match_daily_scores"); n != 0 {
				t.Errorf("%d rows are left", n)
			}
			if err := c.store.FinishMatch(t.Context(), lease, someResults()); err != nil {
				t.Errorf("the match cannot end any more: %v", err)
			}
		})
	}
}

// A match from before there were results is finished, but nobody can say how.
func TestFinishedMatches(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.exec("UPDATE matches SET status = 'finished', winner_seat = 1")
	_, err := c.store.Results(t.Context(), c.match)
	wantErr(t, "an old match", err, store.ErrNotFound)

	ids := []store.MatchID{c.match}
	for range 21 {
		id := createMatch(t, c.store, newMatch(c.alice))
		c.exec("UPDATE matches SET status = 'finished', finished_at = now() WHERE id = $1", id)
		ids = append(ids, id)
	}
	createMatch(t, c.store, newMatch(c.alice))
	list, err := c.store.FinishedMatches(t.Context(), c.alice, time.Time{})
	if err != nil || len(list) != 20 {
		t.Fatalf("%d matches, %v", len(list), err)
	}
	for i, m := range list { // The newest one is first. The one without a time is the oldest.
		if want := ids[len(ids)-1-i]; m.ID != want {
			t.Errorf("match %d is %s, want %s", i, m.ID, want)
		}
	}
	if list, err := c.store.FinishedMatches(t.Context(), c.bob, time.Time{}); err != nil || len(list) != 1 || list[0].ID != c.match || len(list[0].Seats) != 4 {
		t.Errorf("list of the other player %+v, %v", list, err)
	}
	if list, err := c.store.FinishedMatches(t.Context(), c.dora, time.Time{}); err != nil || len(list) != 0 {
		t.Errorf("list of an outsider %+v, %v", list, err)
	}

	// Two ended at a known time. The rest ended just now, and nobody knows when the oldest one did.
	since := time.Now().Add(-30 * 24 * time.Hour).Truncate(time.Microsecond)
	c.exec("UPDATE matches SET finished_at = $2 WHERE id = $1", ids[1], since)
	c.exec("UPDATE matches SET finished_at = $2 WHERE id = $1", ids[2], since.Add(time.Microsecond))
	c.exec("DELETE FROM matches WHERE id = ANY($1)", ids[3:])
	list, err = c.store.FinishedMatches(t.Context(), c.alice, since)
	if err != nil || len(list) != 2 || list[0].ID != ids[2] || list[1].ID != ids[0] {
		t.Errorf("list since a time %+v, %v", list, err)
	}
}
