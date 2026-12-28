package store_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestVisits(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	last := func(user store.UserID, want int64) {
		t.Helper()
		if visit, err := c.store.LastVisit(t.Context(), c.match, user); err != nil || visit != (store.Visit{Last: want}) {
			t.Errorf("LastVisit() = %+v, %v, want %d", visit, err, want)
		}
	}
	visit := func(user store.UserID, tick int64) {
		t.Helper()
		if err := c.store.SaveVisit(t.Context(), c.match, user, tick); err != nil {
			t.Fatal(err)
		}
	}
	last(c.alice, 0)
	visit(c.alice, 70)
	visit(c.alice, 50) // An older socket that closes late.
	last(c.alice, 70)
	last(c.bob, 0)

	visits := func(want map[int]int64) {
		t.Helper()
		if got, err := c.store.LastVisits(t.Context(), c.match); err != nil || !maps.Equal(got, want) {
			t.Errorf("LastVisits() = %v, %v, want %v", got, err, want)
		}
	}
	visits(map[int]int64{1: 70, 2: 0, 3: 0})
	c.exec("UPDATE match_seats SET joined_tick = 40 WHERE match_id = $1 AND seat_no = 2", c.match)
	visits(map[int]int64{1: 70, 2: 40, 3: 0})
	c.exec("UPDATE match_seats SET joined_tick = NULL WHERE match_id = $1 AND seat_no = 2", c.match)

	visit(c.dora, 9) // Has no seat.
	c.exec("UPDATE match_seats SET controller = 'bot', bot_level = 'easy' WHERE match_id = $1 AND seat_no = 2", c.match)
	visit(c.bob, 9)
	for _, user := range []store.UserID{c.dora, c.bob} {
		if _, err := c.store.LastVisit(t.Context(), c.match, user); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("without a seat: %v", err)
		}
	}
	visits(map[int]int64{1: 70, 3: 0}) // Nobody waits for the player of a bot.
	var seen int
	if err := c.pool.QueryRow(t.Context(), "SELECT count(last_seen_tick) FROM match_seats").Scan(&seen); err != nil || seen != 1 {
		t.Errorf("%d seats have a visit, %v", seen, err)
	}
}
