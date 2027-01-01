package vision

import (
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// fakeMinors answers what a test sets.
type fakeMinors struct {
	suits    map[world.NationID][]diplomacy.Suit
	revision uint64
}

func (f *fakeMinors) Suits(n world.NationID) []diplomacy.Suit { return f.suits[n] }
func (f *fakeMinors) Revision() uint64                        { return f.revision }

func (f *fakeMinors) Met(nation, minor world.NationID) bool {
	return slices.ContainsFunc(f.suits[nation], func(s diplomacy.Suit) bool { return s.Minor == minor })
}

// minorWorld has nation_a, nation_b and nation_c as 1 to 3, and the minor nations small and tiny as 4 and 5.
func minorWorld(t *testing.T) *world.World {
	t.Helper()
	files := worldtest.Files()
	files["nations/minor.yaml"] = &fstest.MapFile{Data: []byte(`- {key: small, name: N, culture: test, sources: ["Test fixture, not a real source"], minor: true, capital: province_2_2, provinces: [province_2_2]}
- {key: tiny, name: N, culture: test, sources: ["Test fixture, not a real source"], minor: true, capital: province_3_1, provinces: [province_3_1]}
`)}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.New(set, []string{"nation_a", "nation_b", "nation_c"})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// The first two nations are allies. Each is told only of its own dealings with a minor nation.
func TestMinorNationsInViews(t *testing.T) {
	const small, tiny = 4, 5
	var l leagues
	l.set(1, 2, true)
	v := start(minorWorld(t), l.params(1))
	minors := &fakeMinors{suits: map[world.NationID][]diplomacy.Suit{}}
	relations := &fakeRelations{list: map[world.NationID][]diplomacy.Standing{}}
	wars := &fakeWars{
		wars: []diplomacy.War{{Aggressor: 3, Defender: small, Since: 1}, {Aggressor: 2, Defender: 3, Since: 2}},
	}
	for n := world.NationID(1); n <= 3; n++ {
		for other := world.NationID(1); other <= tiny; other++ {
			relations.list[n] = append(relations.list[n], diplomacy.Standing{Nation: other, Reputation: 70})
		}
	}
	v.books.Minors, v.books.Relations, v.books.Wars = minors, relations, wars
	c, other := connect(t, v, 1), connect(t, v, 2)
	tick := kernel.Tick(0)
	next := func() {
		t.Helper()
		tick++
		v.Update(tick)
		for _, x := range []*connection{c, other} {
			x.receive(t)
		}
		if now := snapshot(t, v, 1).GetMinorNations(); !slices.EqualFunc(now, c.minors, equalMinors) {
			t.Fatalf("the client has %v, a snapshot %v", c.minors, now)
		}
	}
	knows := func() (nations []string) {
		for _, r := range snapshot(t, v, 1).GetRelations() {
			nations = append(nations, r.GetNation())
		}
		return nations
	}
	next()
	if len(c.minors) != 0 || len(c.warfare.GetWars()) != 1 || !slices.Equal(knows(), []string{"nation_a", "nation_b", "nation_c"}) {
		t.Errorf("before it knows any: %v, %v and %v", c.minors, c.warfare, knows())
	}

	minors.suits[1] = []diplomacy.Suit{
		{Minor: tiny, Rank: diplomacy.Equal},
		{Minor: small, Favour: 40, Change: -1, Subsidy: 50, Unpaid: true, Rank: diplomacy.Behind},
	}
	minors.revision++
	next()
	want := []*pb.MinorNation{
		{Nation: "small", Favour: 40, Change: -1, Subsidy: 50, Unpaid: true, Rank: pb.SuitorRank_SUITOR_RANK_BEHIND},
		{Nation: "tiny", Rank: pb.SuitorRank_SUITOR_RANK_EQUAL},
	}
	if !slices.EqualFunc(c.minors, want, equalMinors) {
		t.Errorf("minor nations %v, want %v", c.minors, want)
	}
	if len(c.warfare.GetWars()) != 2 || !slices.Contains(knows(), "small") || !slices.Contains(knows(), "tiny") {
		t.Errorf("once it knows them: %v and %v", c.warfare, knows())
	}
	if len(other.minors) != 0 || len(other.warfare.GetWars()) != 1 {
		t.Errorf("another nation has %v and %v", other.minors, other.warfare)
	}

	for _, tt := range []struct {
		suit diplomacy.Suit
		want *pb.MinorNation
	}{
		{diplomacy.Suit{Fate: diplomacy.Joined, Mine: true, Courted: true}, &pb.MinorNation{Fate: pb.MinorFate_MINOR_FATE_JOINED_VIEWER, Courted: true}},
		{diplomacy.Suit{Fate: diplomacy.Joined, Courted: true}, &pb.MinorNation{Fate: pb.MinorFate_MINOR_FATE_JOINED_OTHER, Courted: true}},
		// Whoever did not court it is not told that it joined somebody.
		{diplomacy.Suit{Fate: diplomacy.Joined}, &pb.MinorNation{Fate: pb.MinorFate_MINOR_FATE_GONE}},
		{diplomacy.Suit{Fate: diplomacy.Gone}, &pb.MinorNation{Fate: pb.MinorFate_MINOR_FATE_GONE}},
		{diplomacy.Suit{Rank: diplomacy.Ahead, Favour: 1}, &pb.MinorNation{Rank: pb.SuitorRank_SUITOR_RANK_AHEAD, Favour: 1}},
	} {
		tt.suit.Minor, tt.want.Nation = small, "small"
		minors.suits[1] = []diplomacy.Suit{tt.suit, {Minor: tiny, Rank: diplomacy.Equal}}
		minors.revision++
		next()
		if !proto.Equal(c.minors[0], tt.want) {
			t.Errorf("%+v is shown as %v, want %v", tt.suit, c.minors[0], tt.want)
		}
	}
	if s := v.nations[small]; s.relations != nil || s.warfare != nil || s.minors != nil {
		t.Error("parts of a view are made for a minor nation")
	}
}

// Without a book about them, minor nations are secret.
func TestHidesMinorNationsWithoutABook(t *testing.T) {
	v := start(minorWorld(t), ranges(1))
	if !v.hides(1, 4) || v.hides(1, 2) {
		t.Error("the wrong nations are hidden")
	}
}
