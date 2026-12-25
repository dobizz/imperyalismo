package state

import (
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func embarkCommand(ship uint64, units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_EmbarkUnits{EmbarkUnits: &pb.EmbarkUnits{Units: units, Ship: ship}}}
}

func disembarkCommand(at world.Hex, ships ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_DisembarkShips{DisembarkShips: &pb.DisembarkShips{
		Ships: ships, Column: uint32(at.Col()), Row: uint32(at.Row()), //nolint:gosec // On the map.
	}}}
}

// coast is England and France, with England's coast near its capital: a hex of land, and water next to it that has
// more water next to it.
type coast struct {
	*testing.T
	m               *Match
	england, france world.NationID
	land, sea, open world.Hex
}

func newCoast(t *testing.T) *coast {
	t.Helper()
	c := &coast{T: t, m: duel(t)}
	c.england, c.france = nationAt(t, c.m, 1), nationAt(t, c.m, 2)
	w := c.m.State().World
	dry := func(h world.Hex) bool { return !w.Tile(h).Terrain.IsSea() }
	for _, h := range townOf(t, c.m, c.england).Range(12) {
		if !dry(h) {
			continue
		}
		for _, sea := range h.Neighbours() {
			if dry(sea) {
				continue
			}
			for _, open := range sea.Neighbours() {
				if !dry(open) && len(slices.DeleteFunc(open.Range(3), dry)) > 15 {
					c.land, c.sea, c.open = h, sea, open
					return c
				}
			}
		}
	}
	t.Fatal("no coast")
	return nil
}

func (c *coast) add(owner world.NationID, kind string, at world.Hex) world.UnitID {
	c.Helper()
	id, err := c.m.State().Military.AddUnit(c.m.State().World, owner, kind, at)
	if err != nil {
		c.Fatal(err)
	}
	return id
}

// look works out the first view again, after units were added to a match that has not run.
func (c *coast) look() {
	c.Helper()
	if err := c.m.vision.Attach(c.m.State().World, c.m.State().books()); err != nil {
		c.Fatal(err)
	}
}

// ids returns the IDs that a seat has for the units of a nation of one type.
func (c *coast) ids(seat kernel.Seat, owner, kind string) []uint64 {
	c.Helper()
	view, ok := c.m.View(seat)
	if !ok {
		c.Fatal("no view")
	}
	var ids []uint64
	for _, u := range view.GetUnits() {
		if u.GetOwner() == owner && u.GetType() == kind {
			ids = append(ids, u.GetId())
		}
	}
	return ids
}

func (c *coast) unit(seat kernel.Seat, id uint64) *pb.Unit {
	c.Helper()
	view, _ := c.m.View(seat)
	at := slices.IndexFunc(view.GetUnits(), func(u *pb.Unit) bool { return u.GetId() == id })
	if at < 0 {
		c.Fatalf("unit %d is not seen", id)
	}
	return view.GetUnits()[at]
}

func (c *coast) sends(seat kernel.Seat, command *pb.Command, want kernel.Result) {
	c.Helper()
	if got := send(c.T, c.m, seat, command); got != want {
		c.Errorf("%v: result %d, want %d", command, got, want)
	}
}

// until runs the match until something is so.
func (c *coast) until(what string, so func() bool) {
	c.Helper()
	for range 20 * int(kernel.Economy) {
		if so() {
			return
		}
		steps(c.T, c.m, c.m.Tick()+1)
	}
	c.Fatalf("never: %s", what)
}

func (c *coast) people() (total kernel.Quantity) {
	for p := range c.m.State().World.Provinces() {
		if p.Owner == c.england {
			total += c.m.State().Economy.Population(p.ID)
		}
	}
	return total
}

func TestEmbarkCommandsRefuse(t *testing.T) {
	t.Parallel()
	c := newCoast(t)
	c.add(c.england, "junks", c.sea)
	c.add(c.england, "pikemen", c.land)
	c.add(c.france, "merchant_ships", c.sea)
	c.look()
	ship, man := c.ids(1, "england", "junks")[0], c.ids(1, "england", "pikemen")[0]
	foreign := c.ids(1, "france", "merchant_ships")[0]
	offMap := disembarkCommand(c.land, ship)
	offMap.GetDisembarkShips().Column = world.Width
	const (
		refused, malformed = kernel.InvalidTarget, kernel.Malformed
		not                = kernel.NotAble
	)
	for _, tt := range []struct {
		command *pb.Command
		want    kernel.Result
	}{
		{embarkCommand(ship), malformed},
		{embarkCommand(0, man), malformed},
		{disembarkCommand(c.land), malformed},
		{offMap, malformed},
		{embarkCommand(foreign, man), refused},
		{embarkCommand(12345, man), refused},
		{embarkCommand(ship, man, foreign), refused},
		{disembarkCommand(c.land, foreign), refused},
		{disembarkCommand(c.land, ship), not},
		{embarkCommand(man, man), not},
	} {
		c.sends(1, tt.command, tt.want)
	}
}

// A voyage by commands: the owner sees who is aboard, nobody else does, and a match that is read from a snapshot on
// the way goes on in the same way.
func TestVoyage(t *testing.T) {
	t.Parallel()
	c := newCoast(t)
	c.add(c.england, "merchant_ships", c.sea)
	c.add(c.england, "pikemen", c.land)
	c.add(c.france, "galleys", c.open) // France watches.
	c.look()
	ship, man := c.ids(1, "england", "merchant_ships")[0], c.ids(1, "england", "pikemen")[0]
	before := c.ids(2, "england", "pikemen")
	if len(before) != 1 {
		t.Fatalf("France sees %v", before)
	}
	feed, ok := c.m.Feed(1)
	if !ok {
		t.Fatal("no feed")
	}
	feed.Next()
	theirs, _ := c.m.Feed(2)
	theirs.Next()
	c.sends(1, embarkCommand(ship, man), kernel.Accepted)
	if order := c.unit(1, man).GetOrder(); order.GetKind() != pb.OrderKind_ORDER_KIND_EMBARK || order.GetTarget() != ship {
		t.Errorf("the order is %v", order)
	}
	var told []uint64
	var removed []uint64
	for c.unit(1, man).GetAboard() == 0 {
		steps(t, c.m, c.m.Tick()+1)
		for _, move := range feed.Next().GetViewDelta().GetMovedUnits() {
			if move.Aboard != nil {
				told = append(told, move.GetAboard())
			}
		}
		removed = append(removed, theirs.Next().GetViewDelta().GetRemovedUnits()...)
		if c.m.Tick() > 400 {
			t.Fatal("it never boards")
		}
	}
	if !slices.Equal(told, []uint64{ship}) || !slices.Equal(removed, before) {
		t.Errorf("the owner is told %v, and France loses %v", told, removed)
	}
	if u := c.unit(1, man); u.GetColumn() != c.unit(1, ship).GetColumn() || u.GetRow() != c.unit(1, ship).GetRow() {
		t.Errorf("the passenger is elsewhere: %v", u)
	}
	for _, seen := range []*pb.Unit{strengths(t, c.m, 2)["england"]} {
		if seen.GetType() != "merchant_ships" || seen.GetAboard() != 0 {
			t.Errorf("France sees %v", seen)
		}
	}
	if len(c.ids(2, "england", "pikemen")) != 0 {
		t.Error("France sees the passenger")
	}
	c.sends(1, marchCommand(c.land, man), kernel.NotAble)
	c.sends(1, stopCommand(man), kernel.NotAble)
	c.sends(1, stanceCommand(pb.Stance_STANCE_HOLD, man), kernel.NotAble)
	c.sends(1, disbandCommand(man), kernel.NotAble)
	c.sends(1, disbandCommand(ship), kernel.NotAble)
	c.sends(1, disembarkCommand(c.land, ship), kernel.Accepted)
	if order := c.unit(1, ship).GetOrder(); order.GetKind() != pb.OrderKind_ORDER_KIND_DISEMBARK || len(order.GetHexes()) != 1 {
		t.Errorf("the order is %v", order)
	}
	restored, err := Restore(snapshot(t, c.m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	last := c.m.Tick() + 500
	for _, m := range []*Match{c.m, restored} {
		steps(t, m, last)
	}
	if hash(t, c.m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
	if c.unit(1, man).GetAboard() != 0 || c.unit(1, man).GetOrder() != nil {
		t.Errorf("not ashore: %v", c.unit(1, man))
	}
	// To France it is a new unit.
	if after := c.ids(2, "england", "pikemen"); len(after) != 1 || after[0] == before[0] {
		t.Errorf("France saw %v and sees %v", before, after)
	}
}

// The check of task P5-08: a transport that is sunk takes its passengers with it, with their people.
func TestSinkingATransport(t *testing.T) {
	t.Parallel()
	c := newCoast(t)
	ship := c.add(c.england, "merchant_ships", c.sea)
	men := []world.UnitID{c.add(c.england, "pikemen", c.land), c.add(c.england, "archers", c.land)}
	c.add(c.france, "galleys", c.open)
	c.look()
	own := c.ids(1, "england", "merchant_ships")[0]
	aboard := append(c.ids(1, "england", "pikemen"), c.ids(1, "england", "archers")...)
	c.sends(1, embarkCommand(own, aboard...), kernel.Accepted)
	c.until("they are aboard", func() bool {
		return c.unit(1, aboard[0]).GetAboard() == own && c.unit(1, aboard[1]).GetAboard() == own
	})
	people := c.people()
	feeds := map[kernel.Seat][]uint64{}
	ours, _ := c.m.Feed(1)
	theirs, _ := c.m.Feed(2)
	ours.Next()
	theirs.Next()
	seenByThem := c.ids(2, "england", "merchant_ships")
	enemies := c.ids(1, "france", "galleys")
	c.m.State().atWar = func(a, _ world.NationID) bool { return a == c.france }
	c.until("the ship is sunk", func() bool {
		_, afloat := c.m.State().World.Unit(ship)
		feeds[1] = append(feeds[1], ours.Next().GetViewDelta().GetRemovedUnits()...)
		feeds[2] = append(feeds[2], theirs.Next().GetViewDelta().GetRemovedUnits()...)
		return !afloat
	})
	steps(t, c.m, c.m.Tick()+1)
	feeds[1] = append(feeds[1], ours.Next().GetViewDelta().GetRemovedUnits()...)
	feeds[2] = append(feeds[2], theirs.Next().GetViewDelta().GetRemovedUnits()...)
	for _, id := range men {
		if _, ok := c.m.State().World.Unit(id); ok {
			t.Error("a passenger survives")
		}
	}
	if got := c.people(); got > people {
		t.Errorf("the people came back: %d, before %d", got, people)
	}
	// England also loses sight of the galleys, which nothing of its own is near any more.
	lost := append([]uint64{own}, aboard...)
	feeds[1] = slices.DeleteFunc(feeds[1], func(id uint64) bool { return slices.Contains(enemies, id) })
	slices.Sort(lost)
	slices.Sort(feeds[1])
	if !slices.Equal(feeds[1], lost) || !slices.Equal(feeds[2], seenByThem) {
		t.Errorf("England loses %v and France %v, want %v and %v", feeds[1], feeds[2], lost, seenByThem)
	}
}

// The check of task P5-08: no order puts a ship on land, or a land unit on water unless it is aboard one. Both
// nations are at war, give every kind of order to hexes on both sides of the coast, recruit, and have units that
// lose their morale.
func TestShipsKeepToTheSea(t *testing.T) {
	t.Parallel()
	c := newCoast(t)
	w := c.m.State().World
	rng := rand.New(rand.NewPCG(8, 5)) //nolint:gosec // A repeatable test.
	war := func(_, _ world.NationID) bool { return true }
	for _, nation := range []world.NationID{c.england, c.france} {
		for _, asset := range []economy.Asset{economy.Money, "arms", "lumber", "fabric", "grain", "gunpowder"} {
			give(t, c.m, nation, asset, 100_000_000)
		}
		for _, kind := range []string{"pikemen", "lancers", "archers", "catapults"} {
			c.add(nation, kind, c.land)
		}
		for _, kind := range []string{"merchant_ships", "junks", "galleys"} {
			c.add(nation, kind, c.sea)
		}
	}
	c.look()
	shore := c.sea.Range(5)
	province := func(nation world.NationID) string {
		n, _ := w.Nation(nation)
		p, _ := w.Province(n.Capital)
		return p.Key
	}
	check := func() {
		t.Helper()
		for u := range w.Units() {
			kind, _ := w.Content().Units.Get(u.Type)
			sea := w.Tile(u.Hex).Terrain.IsSea()
			switch ship, ok := w.Unit(u.Carrier); {
			case u.Carrier != 0:
				if !ok || ship.Hex != u.Hex || !sea || kind.Naval() {
					t.Fatalf("tick %d: unit %d is aboard %d", c.m.Tick(), u.ID, u.Carrier)
				}
			case sea != kind.Naval():
				t.Fatalf("tick %d: the %s %d are on %v", c.m.Tick(), u.Type, u.ID, w.Tile(u.Hex).Terrain)
			}
		}
	}
	accepted := map[string]int{}
	boarded, landed, routed := 0, 0, 0
	carried := map[world.UnitID]bool{}
	var number uint64
	for c.m.Tick() < 40_000 {
		// War comes and goes, so that there is peace enough to make a voyage.
		c.m.State().atWar = nil
		if c.m.Tick()%3000 > 2000 {
			c.m.State().atWar = war
		}
		if c.m.Tick()%150 == 0 {
			seat := kernel.Seat(1 + rng.IntN(2)) //nolint:gosec // Two.
			nation := nationAt(t, c.m, seat)
			view, _ := c.m.View(seat)
			var ships, all, foreign, land, laden []uint64
			for _, u := range view.GetUnits() {
				if u.GetOwner() != map[kernel.Seat]string{1: "england", 2: "france"}[seat] {
					foreign = append(foreign, u.GetId())
					continue
				}
				all = append(all, u.GetId())
				if kind, _ := w.Content().Units.Get(u.GetType()); kind.Naval() {
					ships = append(ships, u.GetId())
				} else if u.GetAboard() == 0 {
					land = append(land, u.GetId())
				}
				if u.GetAboard() != 0 {
					laden = append(laden, u.GetAboard())
				}
			}
			some := func(list []uint64) []uint64 {
				chosen := []uint64{}
				for _, id := range list {
					if rng.IntN(3) == 0 {
						chosen = append(chosen, id)
					}
				}
				if len(chosen) == 0 && len(list) > 0 {
					chosen = append(chosen, list[rng.IntN(len(list))])
				}
				return chosen
			}
			one := func(list []uint64) uint64 {
				if len(list) == 0 {
					return 1
				}
				return list[rng.IntN(len(list))]
			}
			hex := shore[rng.IntN(len(shore))]
			orders := map[string]*pb.Command{
				"move":      marchCommand(hex, some(all)...),
				"charge":    chargeCommand(hex, some(all)...),
				"attack":    attackCommand(one(foreign), some(all)...),
				"patrol":    patrolCommand([]world.Hex{hex, shore[rng.IntN(len(shore))]}, some(all)...),
				"guard":     guardCommand(hex, some(all)...),
				"escort":    escortCommand(one(all), some(all)...),
				"stance":    stanceCommand(pb.Stance_STANCE_AGGRESSIVE, some(all)...),
				"stop":      stopCommand(some(all)...),
				"embark":    embarkCommand(one(ships), some(all)...),
				"disembark": disembarkCommand(hex, some(ships)...),
				// The same of what can board and land, so that voyages happen.
				"board":   embarkCommand(one(ships), land...),
				"land":    disembarkCommand(hex, laden...),
				"recruit": recruitCommand(province(nation), []string{"pikemen", "galleys"}[rng.IntN(2)]),
			}
			names := []string{
				"move", "charge", "attack", "patrol", "guard", "escort", "stance", "stop", "embark", "disembark", "recruit",
				"board", "board", "board", "board", "land", "land", "land",
			}
			name := names[rng.IntN(len(names))]
			if len(all) > 0 || name == "recruit" {
				number++
				payload, err := proto.Marshal(orders[name])
				if err != nil {
					t.Fatal(err)
				}
				id := kernel.CommandID{byte(number), byte(number >> 8), 1}
				if _, err := c.m.Submit(seat, id, payload); err != nil {
					t.Fatal(err)
				}
				for range kernel.MinDelay {
					steps(t, c.m, c.m.Tick()+1)
					check()
					for _, o := range c.m.Outcomes() {
						if o.Result == kernel.Accepted {
							accepted[name]++
						}
					}
				}
			}
		}
		if rng.IntN(900) == 0 {
			units := slices.Collect(w.Units())
			u := units[rng.IntN(len(units))]
			if err := w.SetMorale(u.ID, 0); err != nil {
				t.Fatal(err)
			}
		}
		steps(t, c.m, c.m.Tick()+1)
		check()
		for u := range w.Units() {
			switch {
			case u.Carrier != 0 && !carried[u.ID]:
				carried[u.ID] = true
				boarded++
			case u.Carrier == 0 && carried[u.ID]:
				carried[u.ID] = false
				landed++
			}
			if !c.m.State().Military.Obeys(u.ID) {
				routed++
			}
		}
	}
	t.Logf("accepted %v, %d boarded, %d landed, %d ticks of rout", accepted, boarded, landed, routed)
	for _, name := range []string{"move", "charge", "attack", "patrol", "guard", "escort", "board", "land", "recruit"} {
		if accepted[name] == 0 {
			t.Errorf("no order to %s was accepted", name)
		}
	}
	if boarded == 0 || landed == 0 || routed == 0 {
		t.Error("some of it never happened")
	}
}
