package state

import (
	"bytes"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func prospectCommand(province string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: province}}}
}

func cancelProspectCommand(province string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelProspecting{
		CancelProspecting: &pb.CancelProspecting{Province: province},
	}}
}

func TestSurveyCommands(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	expect := func(seat kernel.Seat, commands []*pb.Command, want ...kernel.Result) {
		t.Helper()
		if got := sendAll(t, m, seat, commands...); !slices.Equal(got, want) {
			t.Fatalf("results = %v, want %v", got, want)
		}
	}
	// A foreign, a free and a missing province look the same.
	expect(2, []*pb.Command{
		prospectCommand("york"), prospectCommand("acoma"), prospectCommand("atlantis"),
		cancelProspectCommand("york"), cancelProspectCommand("atlantis"),
	}, kernel.InvalidTarget, kernel.InvalidTarget, kernel.InvalidTarget, kernel.InvalidTarget, kernel.InvalidTarget)
	expect(1, []*pb.Command{
		cancelProspectCommand("york"), prospectCommand("york"), prospectCommand("york"), cancelProspectCommand("york"),
		cancelProspectCommand("york"), prospectCommand("york"),
	}, kernel.InvalidTarget, kernel.Accepted, kernel.InvalidTarget, kernel.Accepted, kernel.InvalidTarget, kernel.Accepted)
	expect(1, []*pb.Command{
		prospectCommand(""), cancelProspectCommand(""),
		{Intention: &pb.Command_ProspectProvince{}},
		{Intention: &pb.Command_CancelProspecting{}},
	}, kernel.Malformed, kernel.Malformed, kernel.Malformed, kernel.Malformed)

	// The survey in progress and, later, what it found survive a snapshot.
	york, _ := ownProvince(m.State(), 1, "york")
	for _, last := range []kernel.Tick{300, 30 * 300} {
		for m.Tick() < last {
			if err := m.Step(); err != nil {
				t.Fatal(err)
			}
		}
		restored, err := Restore(snapshot(t, m), config.Content)
		if err != nil {
			t.Fatal(err)
		}
		if hash(t, restored) != hash(t, m) {
			t.Error("the restored match differs")
		}
		if done := last > 300; m.State().Economy.Prospecting(1, york) == done {
			t.Errorf("tick %d: a survey under way: %v", last, !done)
		}
	}
	expect(1, []*pb.Command{prospectCommand("york")}, kernel.InvalidTarget)
}

// Two matches with different deposits give the same bytes until the tick at which a survey ends.
func TestFeedsDifferOnlyOnceASurveyEnds(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france"}
	start := func() *Match {
		m, err := New(config)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	plain, other := start(), start()
	york, _ := ownProvince(plain.State(), 1, "york")
	moveHiddenDeposit(t, other, york)

	const end = kernel.Tick(30 * 300)
	feeds := make([][]byte, 0, 2)
	var sides []*side
	for _, m := range []*Match{plain, other} {
		feed, ok := m.Feed(1)
		if !ok {
			t.Fatal("no feed")
		}
		sides = append(sides, &side{Match: m, feed: feed})
	}
	for i, s := range sides {
		payload, err := proto.Marshal(prospectCommand("york"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Submit(1, kernel.CommandID{byte(i + 1)}, payload); err != nil {
			t.Fatal(err)
		}
	}
	next := func(s *side) []byte {
		data, err := proto.MarshalOptions{Deterministic: true}.Marshal(s.feed.Next())
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for plain.Tick() <= end {
		feeds = feeds[:0]
		for _, s := range sides {
			if err := s.Step(); err != nil {
				t.Fatal(err)
			}
			feeds = append(feeds, next(s))
		}
		switch same := bytes.Equal(feeds[0], feeds[1]); {
		case plain.Tick() < end && !same:
			t.Fatalf("tick %d: the player can tell the matches apart", plain.Tick())
		case plain.Tick() == end && same:
			t.Fatal("the survey has ended, but the matches look the same")
		case plain.Tick() == end:
			return
		}
	}
	t.Fatal("the run ended before the survey")
}

// moveHiddenDeposit puts a hidden deposit of another province into one that has none of that place.
func moveHiddenDeposit(t *testing.T, m *Match, to world.ProvinceID) {
	t.Helper()
	p := &pair{t: t, other: &side{Match: m}}
	rows := p.deposits()
	w := m.State().World
	taken := map[world.Hex]bool{} // For lookup only.
	for _, d := range rows {
		taken[d.Hex] = true
	}
	for row := range world.Height {
		for col := range world.Width {
			h, err := world.HexAt(col, row)
			if err != nil {
				t.Fatal(err)
			}
			if w.Tile(h).Province != to || taken[h] {
				continue
			}
			for i := range rows {
				if rows[i].Hidden && w.Tile(rows[i].Hex).Province != to {
					rows[i].Hex = h
					return
				}
			}
		}
	}
	t.Fatal("no deposit to move")
}
