package state

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// outpost is a match in which England has a unit at home, and France one that watches a unit of Denmark at a place far
// away from everybody.
type outpost struct {
	*Match
	t                    *testing.T
	england, france      world.NationID
	own, scout, stranger world.UnitID
	place                world.Hex
	treaty               uint32
}

func newOutpost(t *testing.T) *outpost {
	t.Helper()
	m := concert(t)
	o := &outpost{Match: m, t: t, england: nationAt(t, m, english), france: nationAt(t, m, french)}
	o.place = wilderness(t, m)
	o.own = o.add(o.england, townOf(t, m, o.england))
	o.scout = o.add(o.france, o.place)
	o.stranger = o.add(nationAt(t, m, danish), o.place.Neighbours()[0])
	reattach(t, m)
	if o.level() != vision.Unexplored {
		t.Fatal("England has seen the place already")
	}
	o.treaty = sign(t, m, english, french, pactTerm(diplomacy.PactAlliance))
	return o
}

// wilderness returns a hex in the middle of much land, out of sight of all nations.
func wilderness(t *testing.T, m *Match) world.Hex {
	t.Helper()
	w := m.State().World
	for _, l := range landOf(t, w) {
		if !slices.ContainsFunc(l.hex.Range(8), func(h world.Hex) bool {
			x, ok := w.Province(w.Tile(h).Province)
			terrain := w.Tile(h).Terrain
			return !ok || x.Sea || x.Owner != 0 || terrain == world.Mountains || slices.ContainsFunc(slices.Collect(w.Nations()), func(n world.Nation) bool {
				return m.vision.Vision().Level(n.ID, h) != vision.Unexplored
			})
		}) {
			return l.hex
		}
	}
	t.Fatal("there is no wilderness")
	return world.Hex{}
}

func (o *outpost) add(owner world.NationID, h world.Hex) world.UnitID {
	o.t.Helper()
	id, err := o.State().World.AddUnit(owner, "pikemen", h)
	if err != nil {
		o.t.Fatal(err)
	}
	return id
}

// level is how well England knows the place.
func (o *outpost) level() vision.Level { return o.vision.Vision().Level(o.england, o.place) }

// id returns the ID that England has for a unit, or 0.
func (o *outpost) id(unit world.UnitID) uint64 {
	o.t.Helper()
	view, _ := o.View(english)
	for _, u := range view.GetUnits() {
		if server, _ := o.vision.Vision().Unit(o.england, u.GetId()); server == unit {
			return u.GetId()
		}
	}
	return 0
}

// England sees with the eyes of France from the tick of the signature, and no longer from the tick in which the alliance
// ends, whatever ends it. What goes on there then changes nothing that England is sent.
func TestSharedVisionEndsWithTheAlliance(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*outpost){
		"broken by England": func(o *outpost) { must(o.t, o.Match, english, breakWith("france", o.treaty)) },
		"broken by France":  func(o *outpost) { must(o.t, o.Match, french, breakWith("england", o.treaty)) },
		"a notice of war":   func(o *outpost) { must(o.t, o.Match, french, warCommand("england")) },
		"a refused call": func(o *outpost) {
			giveCause(o.t, o.Match, english, venetian)
			must(o.t, o.Match, english, warCommand("venice"))
			must(o.t, o.Match, french, answer("england", "venice", false))
		},
		"its time": func(o *outpost) {
			nextEconomyTick(o.t, o.Match)
			if err := o.State().Treaties.Run(o.Tick()+721*hour, o.State().Ledger, o.State().Relations); err != nil {
				o.t.Fatal(err)
			}
			steps(o.t, o.Match, o.Tick()+1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOutpost(t)
			if o.level() != vision.Visible || o.id(o.stranger) == 0 || o.id(o.scout) == 0 {
				t.Fatalf("England has level %d of the place", o.level())
			}
			id := o.id(o.stranger)
			end(o)
			if pact(t, o.Match, english, french) != diplomacy.NoPact {
				t.Fatal("the alliance goes on")
			}
			if o.level() != vision.Explored || o.id(o.stranger) != 0 {
				t.Errorf("England has level %d of the place", o.level())
			}
			if got := send(t, o.Match, english, attackCommand(id, o.id(o.own))); got != kernel.InvalidTarget {
				t.Errorf("an attack on a unit that only France sees gives %d", got)
			}
			before, _ := o.View(english)
			if len(before.GetLastSeenUnits()) < 2 {
				t.Errorf("England remembers %v", before.GetLastSeenUnits())
			}
			o.add(o.france, o.place)
			if err := o.State().World.MoveUnit(o.stranger, o.place); err != nil {
				t.Fatal(err)
			}
			if err := o.State().World.RemoveUnit(o.scout); err != nil {
				t.Fatal(err)
			}
			steps(t, o.Match, o.Tick()+1)
			after, _ := o.View(english)
			if !proto.Equal(&pb.ViewSnapshot{Hexes: after.Hexes, Units: after.Units, LastSeenUnits: after.LastSeenUnits},
				&pb.ViewSnapshot{Hexes: before.Hexes, Units: before.Units, LastSeenUnits: before.LastSeenUnits}) {
				t.Error("England notices what only France sees")
			}
		})
	}
}

// An order to go after a unit that an ally sees ends like any other whose target is lost: where it was last seen.
func TestAttackOnWhatAnAllySaw(t *testing.T) {
	t.Parallel()
	o := newOutpost(t)
	declare(t, o.Match, english, danish)
	near := o.place.Neighbours()[3].Neighbours()[3].Neighbours()[3].Neighbours()[3].Neighbours()[3]
	hunter := o.add(o.england, near)
	steps(t, o.Match, o.Tick()+1)
	must(t, o.Match, english, attackCommand(o.id(o.stranger), o.id(hunter)))
	goal := func() world.Hex {
		t.Helper()
		for x := range o.State().Military.Orders() {
			if x.Unit == hunter {
				return x.Goal
			}
		}
		t.Fatal("the unit has no order")
		return world.Hex{}
	}
	u, _ := o.State().World.Unit(o.stranger)
	last := u.Hex
	must(t, o.Match, french, breakWith("england", o.treaty))
	if err := o.State().World.MoveUnit(o.stranger, o.place.Neighbours()[1].Neighbours()[1]); err != nil {
		t.Fatal(err)
	}
	if o.vision.Vision().Level(o.england, last) == vision.Visible {
		t.Fatal("the hunter sees the place itself")
	}
	steps(t, o.Match, o.Tick()+2)
	if got := goal(); got != last {
		t.Errorf("the unit goes to %v, want %v, where France last saw the target", got, last)
	}
}

// A match that was saved during the alliance or after it goes on as it would have.
func TestSharedVisionInASnapshot(t *testing.T) {
	t.Parallel()
	o := newOutpost(t)
	check := func(when string) {
		t.Helper()
		again, err := Restore(snapshot(t, o.Match), o.State().World.Content())
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if hash(t, again) != hash(t, o.Match) {
				t.Fatalf("%s: the restored match differs", when)
			}
			want, _ := o.View(english)
			if got, _ := again.View(english); !proto.Equal(got, want) {
				t.Errorf("%s: England sees something else in the restored match", when)
			}
			steps(t, again, again.Tick()+1)
			steps(t, o.Match, o.Tick()+1)
		}
	}
	check("during the alliance")
	must(t, o.Match, english, breakWith("france", o.treaty))
	check("after it")
}
