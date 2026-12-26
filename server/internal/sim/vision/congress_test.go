package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// fakeCongress answers what a test sets.
type fakeCongress struct {
	agenda   diplomacy.Agenda
	ballots  map[world.NationID]bool
	claims   map[world.NationID][]diplomacy.Claim
	revision uint64
	asked    int
}

func (f *fakeCongress) Agenda(kernel.Tick) diplomacy.Agenda {
	f.asked++
	return f.agenda
}

func (f *fakeCongress) Ballot(nation world.NationID) (favour, cast bool) {
	favour, cast = f.ballots[nation]
	return favour, cast
}

func (f *fakeCongress) Silence(nation world.NationID) bool             { return nation == 3 }
func (f *fakeCongress) Claims(nation world.NationID) []diplomacy.Claim { return f.claims[nation] }
func (f *fakeCongress) Revision() uint64                               { return f.revision }

// Everybody sees what is public, and of the votes only its own until there is a result.
func TestCongressInViews(t *testing.T) {
	v := start(worldtest.New(), ranges(1))
	book := &fakeCongress{ballots: map[world.NationID]bool{}, claims: map[world.NationID][]diplomacy.Claim{}}
	book.agenda = diplomacy.Agenda{Session: 1, Vote: 100, Decide: 250, Seats: []diplomacy.Seat{{Nation: 1, Weight: 70, Wins: 2}, {Nation: 2, Weight: 10}}}
	v.books.Congress = book
	clients := map[world.NationID]*connection{1: connect(t, v, 1), 2: connect(t, v, 2), 3: connect(t, v, 3)}
	tick := kernel.Tick(0)
	next := func(want map[world.NationID]*pb.Congress) {
		t.Helper()
		tick++
		v.Update(tick)
		for n, c := range clients {
			c.receive(t)
			if now := snapshot(t, v, n).GetCongress(); !proto.Equal(now, want[n]) || !proto.Equal(c.congress, want[n]) {
				t.Fatalf("nation %d has %v and in a snapshot %v, want %v", n, c.congress, now, want[n])
			}
		}
	}
	all := func(change func(world.NationID, *pb.Congress)) map[world.NationID]*pb.Congress {
		want := map[world.NationID]*pb.Congress{}
		for n := range clients {
			want[n] = &pb.Congress{Session: 1, VoteTick: 100, DecideTick: 250, Delegates: []*pb.Delegate{
				{Nation: "nation_a", Votes: 70, Wins: 2}, {Nation: "nation_b", Votes: 10},
			}}
			change(n, want[n])
		}
		return want
	}
	next(all(func(world.NationID, *pb.Congress) {}))
	asked := book.asked
	next(all(func(world.NationID, *pb.Congress) {}))
	if book.asked != asked {
		t.Error("the agenda is worked out again although nothing changed")
	}

	// Claims can change without the Congress, and are only for who has them.
	book.claims[1] = []diplomacy.Claim{{Province: 2, Holder: 2}, {Province: 1, Holder: 3}}
	claims := []*pb.CongressClaim{{Province: "province_a", Nation: "nation_c"}, {Province: "province_b", Nation: "nation_b"}}
	for i, id := range []world.ProvinceID{1, 2} {
		claims[i].Province = v.provinceKey(id)
	}
	next(all(func(n world.NationID, c *pb.Congress) {
		if n == 1 {
			c.Claims = claims
		}
	}))
	delete(book.claims, 1)

	r := diplomacy.Resolution{Kind: diplomacy.EmbargoResolution, Proposer: 1, Target: 2}
	shown := &pb.Resolution{Kind: pb.ResolutionKind_RESOLUTION_KIND_EMBARGO, Proposer: "nation_a", Nation: "nation_b"}
	book.agenda.Proposals = []diplomacy.Resolution{r}
	book.revision++
	next(all(func(_ world.NationID, c *pb.Congress) { c.Proposals = []*pb.Resolution{shown} }))

	book.agenda.Proposals, book.agenda.Motion = nil, &r
	book.revision++
	motion := func(n world.NationID, c *pb.Congress) { c.Motion, c.MayVote, c.SilentFavour = shown, n == 3, n == 3 }
	next(all(motion))
	book.ballots[3] = false
	book.revision++
	next(all(func(n world.NationID, c *pb.Congress) {
		motion(n, c)
		if n == 3 {
			c.Favour = proto.Bool(false)
		}
	}))

	clear(book.ballots)
	book.agenda.Motion, book.agenda.InForce, book.agenda.Until = nil, &r, 501
	book.agenda.Last = &diplomacy.Outcome{Resolution: r, Session: 1, Verdict: diplomacy.Adopted, Tick: 250, Votes: []diplomacy.Vote{
		{Nation: 1, Weight: 70, Favour: true}, {Nation: 2, Weight: 10},
	}}
	book.revision++
	next(all(func(_ world.NationID, c *pb.Congress) {
		c.InForce, c.UntilTick = shown, 501
		c.Last = &pb.ResolutionResult{
			Session: 1, Resolution: shown, Verdict: pb.ResolutionVerdict_RESOLUTION_VERDICT_ADOPTED, Tick: 250,
			Votes: []*pb.DelegateVote{{Nation: "nation_a", Votes: 70, Favour: true}, {Nation: "nation_b", Votes: 10}},
		}
	}))
}
