package state

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func recruitCommand(province, unit string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: province, Unit: unit}}}
}

func moveRecruitCommand(province string, entry, position uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_MoveRecruitment{
		MoveRecruitment: &pb.MoveRecruitment{Province: province, Recruitment: entry, Position: position},
	}}
}

func cancelRecruitCommand(province string, entry uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelRecruitment{
		CancelRecruitment: &pb.CancelRecruitment{Province: province, Recruitment: entry},
	}}
}

func disbandCommand(unit uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_DisbandUnit{DisbandUnit: &pb.DisbandUnit{Unit: unit}}}
}

// duel returns a match of England in seat 1 and France in seat 2.
func duel(t *testing.T) *Match {
	t.Helper()
	config := fullMatch()
	config.Content = playersOnly()
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func steps(t *testing.T, m *Match, last kernel.Tick) {
	t.Helper()
	for m.Tick() < last {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
}

func give(t *testing.T, m *Match, nation world.NationID, asset economy.Asset, q kernel.Quantity) {
	t.Helper()
	if err := m.State().Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(nation), Asset: asset, Amount: q, Reason: economy.Endowment,
	}); err != nil {
		t.Fatal(err)
	}
}

func townOf(t *testing.T, m *Match, nation world.NationID) world.Hex {
	t.Helper()
	w := m.State().World
	n, _ := w.Nation(nation)
	capital, _ := w.Province(n.Capital)
	town, ok := w.Town(capital.Town)
	if !ok {
		t.Fatal("no town")
	}
	return town.Hex
}

func addUnits(t *testing.T, m *Match, owner world.NationID, kind string, at world.Hex, count int) {
	t.Helper()
	for range count {
		if _, err := m.State().World.AddUnit(owner, kind, at); err != nil {
			t.Fatal(err)
		}
	}
}

func unitIDs(t *testing.T, m *Match, seat kernel.Seat, owner string) []uint64 {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	var ids []uint64
	for _, u := range view.GetUnits() {
		if u.GetOwner() == owner {
			ids = append(ids, u.GetId())
		}
	}
	return ids
}

func TestRecruitmentCommands(t *testing.T) {
	t.Parallel()
	m := duel(t)
	const (
		ok, malformed = kernel.Accepted, kernel.Malformed
		refused, not  = kernel.InvalidTarget, kernel.NotAble
	)
	for _, tt := range []struct {
		name    string
		seat    kernel.Seat
		command *pb.Command
		want    kernel.Result
	}{
		{"recruit", 1, recruitCommand("york", "archers"), ok},
		{"a second", 1, recruitCommand("york", "carracks"), ok},
		{"a third", 1, recruitCommand("york", "pikemen"), ok},
		{"no province", 1, recruitCommand("", "archers"), malformed},
		{"no unit", 1, recruitCommand("york", ""), malformed},
		{"unknown unit", 1, recruitCommand("york", "laser"), malformed},
		{"unit that needs a technology", 1, recruitCommand("york", "musketeers"), not},
		{"foreign province", 2, recruitCommand("york", "archers"), refused},
		{"unknown unit in a foreign province", 2, recruitCommand("york", "laser"), refused},
		{"free province", 2, recruitCommand("acoma", "archers"), refused},
		{"sea zone", 2, recruitCommand("adriatic_sea", "carracks"), refused},
		{"missing province", 2, recruitCommand("atlantis", "archers"), refused},
		{"move", 1, moveRecruitCommand("york", 2, 0), ok},
		{"move without an entry", 1, moveRecruitCommand("york", 0, 1), malformed},
		{"move without a province", 1, moveRecruitCommand("", 1, 1), malformed},
		{"move a missing entry", 1, moveRecruitCommand("york", 9, 0), refused},
		{"move a foreign entry", 2, moveRecruitCommand("york", 1, 0), refused},
		{"move in a missing province", 2, moveRecruitCommand("atlantis", 1, 0), refused},
		{"cancel a foreign entry", 2, cancelRecruitCommand("york", 1), refused},
		{"cancel in a missing province", 2, cancelRecruitCommand("atlantis", 1), refused},
		{"cancel without an entry", 1, cancelRecruitCommand("york", 0), malformed},
		{"cancel", 1, cancelRecruitCommand("york", 1), ok},
		{"cancel again", 1, cancelRecruitCommand("york", 1), refused},
	} {
		if got := sendAll(t, m, tt.seat, tt.command); !slices.Equal(got, []kernel.Result{tt.want}) {
			t.Errorf("%s: results %v, want %d", tt.name, got, tt.want)
		}
	}
	york, _ := ownProvince(m.State(), 1, "york")
	want := []military.Recruits{{ID: 2, Unit: "carracks", Time: 60}, {ID: 3, Unit: "pikemen", Time: 15}}
	if got := m.State().Military.Queue(york); !slices.Equal(got, want) {
		t.Errorf("queue = %+v, want %+v", got, want)
	}
}

// A foreign unit, a hidden one, a missing one and an ID of another player get the same answer.
func TestDisbandCommands(t *testing.T) {
	t.Parallel()
	m := duel(t)
	home := townOf(t, m, 1)
	addUnits(t, m, 2, "pikemen", home, 1)            // England sees it.
	addUnits(t, m, 2, "pikemen", townOf(t, m, 2), 1) // Nobody else sees it.
	addUnits(t, m, 1, "lancers", home, 1)
	if err := m.Step(); err != nil {
		t.Fatal(err)
	}
	own, visible, theirs := unitIDs(t, m, 1, "england"), unitIDs(t, m, 1, "france"), unitIDs(t, m, 2, "france")
	if len(own) != 1 || len(visible) != 1 || len(theirs) != 2 {
		t.Fatalf("units: own %d, visible %d, theirs %d", len(own), len(visible), len(theirs))
	}
	capital := m.State().World.Tile(home).Province
	before := m.State().Economy.Population(capital)
	for _, tt := range []struct {
		name    string
		command *pb.Command
		want    kernel.Result
	}{
		{"foreign", disbandCommand(visible[0]), kernel.InvalidTarget},
		{"hidden", disbandCommand(theirs[0]), kernel.InvalidTarget},
		{"as its owner calls it", disbandCommand(theirs[1]), kernel.InvalidTarget},
		{"missing", disbandCommand(12345), kernel.InvalidTarget},
		{"the ID of the server", disbandCommand(3), kernel.InvalidTarget},
		{"none", disbandCommand(0), kernel.Malformed},
		{"own", disbandCommand(own[0]), kernel.Accepted},
		{"gone", disbandCommand(own[0]), kernel.InvalidTarget},
	} {
		if got := sendAll(t, m, 1, tt.command); !slices.Equal(got, []kernel.Result{tt.want}) {
			t.Errorf("%s: results %v, want %d", tt.name, got, tt.want)
		}
	}
	if after := m.State().Economy.Population(capital); after != before+2000 || len(unitIDs(t, m, 1, "england")) != 0 {
		t.Errorf("%d people before and %d after", before, after)
	}
	// The player sees at once that they are back, and not only after the next economy tick.
	key, _ := m.State().World.Province(capital)
	view, _ := m.View(1)
	for _, p := range view.GetEconomy().GetProvinces() {
		if want := m.State().Economy.People(capital).Laborers; p.GetProvince() == key.Key && p.GetLaborers() != int64(want) {
			t.Errorf("the view has %d laborers, want %d", p.GetLaborers(), want)
		}
	}
	// Twice in one tick: the ID is still in the view then, but the unit is gone.
	addUnits(t, m, 1, "lancers", home, 1)
	if err := m.Step(); err != nil {
		t.Fatal(err)
	}
	again := disbandCommand(unitIDs(t, m, 1, "england")[0])
	if got := sendAll(t, m, 1, again, again); !slices.Equal(got, []kernel.Result{kernel.Accepted, kernel.InvalidTarget}) {
		t.Errorf("twice at once: results %v", got)
	}
}

// A finished unit sees and is seen by the usual rules, from the tick in which it appears.
func TestNewShipIsSeen(t *testing.T) {
	t.Parallel()
	m := duel(t)
	give(t, m, 1, economy.Money, 1_000_000)
	give(t, m, 1, "lumber", 15_000)
	give(t, m, 1, "fabric", 2000)
	if got := sendAll(t, m, 1, recruitCommand("york", "galleys")); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	seen := func(nation world.NationID) int {
		count := 0
		for row := range world.Height {
			for col := range world.Width {
				if h, _ := world.HexAt(col, row); m.vision.Vision().Level(nation, h) == vision.Visible {
					count++
				}
			}
		}
		return count
	}
	const done = 40 * kernel.Tick(kernel.Economy)
	steps(t, m, done-1)
	before := seen(1)
	if len(unitIDs(t, m, 1, "england")) != 0 {
		t.Fatal("the ship was finished too early")
	}
	steps(t, m, done)
	if len(unitIDs(t, m, 1, "england")) != 1 || seen(1) <= before {
		t.Error("England does not see its ship, or nothing more than without it")
	}
	ship, _ := m.State().World.Unit(1)
	if !m.State().World.Tile(ship.Hex).Terrain.IsSea() {
		t.Error("the ship is on land")
	}
	if got, want := len(unitIDs(t, m, 2, "england")) == 1, m.vision.Vision().Level(2, ship.Hex) == vision.Visible; got != want {
		t.Errorf("France sees the ship: %v, want %v", got, want)
	}
	addUnits(t, m, 2, "junks", ship.Hex, 1)
	steps(t, m, done+1)
	if len(unitIDs(t, m, 2, "england")) != 1 {
		t.Error("a ship beside it does not see it")
	}
}

// A nation spends too much on its army, cannot pay it, and is rescued. A replay of the commands and a match
// from a snapshot must give the same.
func TestInsolventArmy(t *testing.T) {
	t.Parallel()
	const minute = kernel.Tick(kernel.Economy)
	type moment struct {
		stage  economy.Stage
		done   int64
		morale kernel.Quantity
	}
	var england world.NationID
	look := func(m *Match) moment {
		york, _ := ownProvince(m.State(), england, "york")
		u, _ := m.State().World.Unit(1)
		q := m.State().Military.Queue(york)
		return moment{m.State().Economy.Finances(m.State().Ledger, england).Stage, q[0].Done, u.Morale}
	}
	start := func() *Match {
		m := duel(t)
		england, _ = m.State().Nation(1)
		addUnits(t, m, england, "field_guns", townOf(t, m, england), 3400) // 1,530 ducats a minute.
		give(t, m, england, "grain", 1_000_000_000)                        // They are fed, so only the pay counts.
		if err := m.vision.Attach(m.State().World, m.State().books()); err != nil {
			t.Fatal(err)
		}
		give(t, m, england, "lumber", 4000)
		if got := sendAll(t, m, 1, recruitCommand("york", "archers"), recruitCommand("york", "archers")); got[1] != kernel.Accepted {
			t.Fatal(got)
		}
		give(t, m, england, economy.Money, 2_000_000)
		return m
	}
	m, replay := start(), start()
	var insolvent kernel.Tick
	for m.Tick() < 30*minute && insolvent == 0 {
		steps(t, m, m.Tick()+minute)
		if now := look(m); now.stage == economy.Insolvent {
			insolvent = m.Tick()
		} else if now.morale != world.FullMorale {
			t.Fatalf("tick %d: %+v", m.Tick(), now)
		}
	}
	first := look(m)
	if insolvent == 0 || first.done < 2 || first.done > 14 || first.morale != world.FullMorale-1 {
		t.Fatalf("insolvent at tick %d with %+v", insolvent, first)
	}
	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	steps(t, replay, insolvent)
	for _, m := range []*Match{m, replay, restored} {
		steps(t, m, insolvent+2*minute)
		if got := look(m); got != (moment{economy.Insolvent, first.done, first.morale - 2}) {
			t.Fatalf("after 2 more minutes: %+v", got)
		}
		// An order waits like the others, and disbanding is possible.
		ids := unitIDs(t, m, 1, "england")
		if got := sendAll(t, m, 1, recruitCommand("york", "archers"), disbandCommand(ids[0])); !slices.Equal(got, []kernel.Result{kernel.Accepted, kernel.Accepted}) {
			t.Fatal(got)
		}
		give(t, m, england, economy.Money, 100_000_000)
		steps(t, m, insolvent+3*minute)
		if got := look(m); got.stage != economy.Solvent || got.done != first.done+1 || got.morale != world.FullMorale {
			t.Fatalf("after the rescue: %+v", got)
		}
	}
	if hash(t, m) != hash(t, replay) || hash(t, m) != hash(t, restored) {
		t.Error("the matches differ")
	}
}

// The owner of a province follows its recruitment and what units take, sees how strong its units are when they are
// new, and learns where its supply reaches. The other nation learns none of it.
func TestMilitaryInTheView(t *testing.T) {
	t.Parallel()
	m := duel(t)
	england := nationAt(t, m, 1)
	give(t, m, england, economy.Money, 1_000_000)
	give(t, m, england, "lumber", 10_000)
	views := func() [2]*pb.ViewSnapshot {
		var list [2]*pb.ViewSnapshot
		for i := range list {
			list[i], _ = m.View(kernel.Seat(i + 1)) //nolint:gosec // 1 and 2.
		}
		return list
	}
	queue := func(view *pb.ViewSnapshot) []*pb.Recruitment {
		for _, p := range view.GetEconomy().GetProvinces() {
			if p.GetProvince() == "york" {
				return p.GetRecruitment()
			}
		}
		return nil
	}
	if got := sendAll(t, m, 1, recruitCommand("york", "archers")); got[0] != kernel.Accepted {
		t.Fatalf("result %d", got[0])
	}
	if q := queue(views()[0]); len(q) != 1 || q[0].GetUnit() != "archers" || q[0].GetPaid() || q[0].GetNeeded() == 0 {
		t.Fatalf("queue %v", q)
	}
	needed := kernel.Tick(queue(views()[0])[0].GetNeeded())
	steps(t, m, kernel.Tick(kernel.Economy)+1)
	if q := queue(views()[0]); len(q) != 1 || !q[0].GetPaid() || q[0].GetDone() != 1 {
		t.Errorf("queue %v", q)
	}
	steps(t, m, needed*kernel.Tick(kernel.Economy)+1)
	got := views()
	if q := queue(got[0]); len(q) != 0 {
		t.Errorf("queue %v", q)
	}
	i := slices.IndexFunc(got[0].GetUnits(), func(u *pb.Unit) bool { return u.GetOwner() == "england" && u.GetType() == "archers" })
	terms := got[0].GetEconomy().GetUnitTerms()
	j := slices.IndexFunc(terms, func(x *pb.UnitTerms) bool { return x.GetUnit() == "archers" })
	if i < 0 || j < 0 || got[0].GetUnits()[i].GetFullStrength() != terms[j].GetStrength() {
		t.Errorf("unit %d and terms %d of %v", i, j, terms)
	}
	if len(got[0].GetSupplyReach().GetLand()) == 0 || proto.Equal(got[0].GetSupplyReach(), got[1].GetSupplyReach()) {
		t.Error("the reach of supply is empty or that of another")
	}
}
