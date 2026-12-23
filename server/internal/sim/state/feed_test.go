package state

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func TestFeedShowsTheViewOfTheSeat(t *testing.T) {
	t.Parallel()
	m := newTestMatch(t)
	for _, seat := range []kernel.Seat{1, 2} {
		feed, ok := m.Feed(seat)
		view, _ := m.View(seat)
		if !ok {
			t.Fatalf("seat %d has no feed", seat)
		}
		got := feed.Next().GetViewSnapshot()
		got.Sequence = 0
		if !proto.Equal(got, view) {
			t.Errorf("the feed of seat %d is of %q, want %q", seat, got.GetNation(), view.GetNation())
		}
	}
	for _, seat := range []kernel.Seat{0, kernel.MaxSeats + 1} {
		if _, ok := m.Feed(seat); ok {
			t.Errorf("seat %d, which does not exist, has a feed", seat)
		}
	}
}
