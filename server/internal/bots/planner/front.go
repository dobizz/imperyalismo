package planner

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// troop is a military unit, or one that is taken to be there.
type troop struct {
	id   uint64
	at   place
	kind *soldiery
	// power is the strength that it fights with. Of a foreign unit it is an estimate from its type and quarters.
	power int64
	owner string

	// The rest is for units of the nation only.
	fit   bool // Rested, whole and supplied enough to be sent into a fight.
	short bool // Of supply.
	order pb.OrderKind
	goal  place // Of an order with a hex.
	busy  bool  // A part of the plan has decided about it in this turn.
}

// town is a town that the nation knows.
type town struct {
	at       place
	province string
	owner    string
	holder   string // Its occupier, or else its owner, as last seen.
	visible  bool
	// refuge is set if units of the nation can live there: its own, one that it occupies, or one of an ally.
	refuge  bool
	capital bool
	fort    bool // As far as the nation knows.
	// lost is set while the enemies that come to it are too strong. Nobody goes there.
	lost bool
}

// front is the summary of a view for war. It is made again in each turn in which there is something to do, and the
// parts of the plan add their orders to it.
type front struct {
	rules   *rules
	view    *pb.ViewSnapshot
	memory  *memory
	nation  string
	tick    int64
	mandate mandate
	room    int // How many commands may still be given.

	enemies []string // The nations at war with this one.
	allies  []string
	pacts   []string // Every nation with which a declaration of war is not a simple matter.

	troops, ships  force // Those of the nation that take orders and are not aboard.
	foes, foeShips force // Hostile units in sight, and those that were seen a short while ago.
	towns          []*town
	capital        *town // Is nil if the nation does not hold it.
	// pressed is set while an enemy threatens a town.
	pressed bool
	// spied is set once a spy got an order in this decision.
	spied bool

	commands []*pb.Command
}

const (
	ticksPerSecond = 5
	// Of a unit that went out of sight, all counts at first, and then less and less until it is forgotten.
	recallTicks = 10 * ticksPerMinute
	forgetTicks = 60 * ticksPerMinute
	// fitMorale is the least morale with which a unit goes to a fight, and fitPercent what it must have left of its
	// strength.
	fitMorale, fitPercent = 600, 40
)

func newFront(r *rules, m *memory, view *pb.ViewSnapshot, room int) *front {
	f := &front{rules: r, memory: m, view: view, nation: view.GetNation(), tick: int64(view.GetTick()), room: room}
	for _, w := range view.GetWarfare().GetWars() {
		switch f.nation {
		case w.GetAggressor():
			f.enemies = append(f.enemies, w.GetDefender())
		case w.GetDefender():
			f.enemies = append(f.enemies, w.GetAggressor())
		}
	}
	for _, p := range view.GetObligations().GetPacts() {
		f.pacts = append(f.pacts, p.GetNation())
		if p.GetKind() == pb.PactKind_PACT_KIND_ALLIANCE {
			f.allies = append(f.allies, p.GetNation())
		}
	}
	return f
}

// command gives the units their orders. What is urgent comes first, and each unit is a matter for only one part.
func (f *front) command(fresh bool) {
	if f.mandate.keep {
		f.hold()
		if fresh {
			f.memory.forget(f.tick)
		}
		return
	}
	if len(f.enemies) > 0 {
		f.defend()
		f.attack()
	}
	if len(f.enemies) == 0 || f.mandate.overreach {
		f.declare()
	}
	if fresh && len(f.borders(nearEnemy, f.isEnemy)) == 0 {
		f.station()
	}
	f.goHome()
	f.sail()
	if fresh {
		f.memory.forget(f.tick)
	}
}

// survey fills in the units and towns.
func (f *front) survey() {
	f.memory.atlas.update(f.view.GetHexes())
	for _, u := range f.view.GetUnits() {
		kind := f.rules.kinds[u.GetType()]
		switch {
		case kind == nil:
		case u.GetOwner() == f.nation:
			if u.GetAboard() == 0 && !u.GetRouted() {
				f.muster(u, kind)
			}
		case slices.Contains(f.enemies, u.GetOwner()):
			f.sight(&troop{
				id: u.GetId(), at: placeAt(u.GetColumn(), u.GetRow()), kind: kind, owner: u.GetOwner(),
				power: kind.strength * int64(u.GetStrength()) / 4,
			})
		}
	}
	f.recall()
	f.surveyTowns()
}

func (f *front) sight(t *troop) {
	if t.kind.naval {
		f.foeShips = append(f.foeShips, t)
	} else {
		f.foes = append(f.foes, t)
	}
}

func (f *front) muster(u *pb.Unit, kind *soldiery) {
	strength, morale := int64(u.GetStrength()), int64(u.GetMorale())
	t := &troop{
		id: u.GetId(), at: placeAt(u.GetColumn(), u.GetRow()), kind: kind, owner: f.nation,
		power: strength * (unit + morale) / (2 * unit), // Without any morale it deals half.
		short: u.GetSupply() >= pb.SupplyStage_SUPPLY_STAGE_SHORT,
		order: u.GetOrder().GetKind(),
	}
	t.fit = !t.short && morale >= fitMorale && strength*100 >= int64(u.GetFullStrength())*fitPercent
	switch {
	case u.GetSupply() == pb.SupplyStage_SUPPLY_STAGE_SHORT:
		t.power = t.power * f.rules.shortSupply / 100
	case t.short || u.GetLacksGoods():
		t.power = t.power * f.rules.noSupply / 100
	}
	if hexes := u.GetOrder().GetHexes(); len(hexes) > 0 {
		t.goal = place(hexes[0]) //nolint:gosec // On the map.
	}
	if kind.naval {
		f.ships = append(f.ships, t)
	} else {
		f.troops = append(f.troops, t)
	}
}

// recall adds the hostile units that are out of sight, from what the view says of the last look at them. One that is
// in sight again somewhere else is not told to be the same, so each unit in sight stands for one of its kind.
func (f *front) recall() {
	again := map[[2]string]int{}
	for _, list := range []force{f.foes, f.foeShips} {
		for _, t := range list {
			again[[2]string{t.owner, t.kind.key}]++
		}
	}
	for _, u := range f.view.GetLastSeenUnits() {
		kind := f.rules.kinds[u.GetType()]
		if kind == nil || !slices.Contains(f.enemies, u.GetOwner()) {
			continue
		}
		at := placeAt(u.GetColumn(), u.GetRow())
		age := f.tick - int64(runAt(f.view.GetHexes(), at).GetLastSeenTick())
		if age >= forgetTicks {
			continue
		}
		if key := [2]string{u.GetOwner(), u.GetType()}; again[key] > 0 {
			again[key]--
			continue
		}
		left := min(forgetTicks-age, forgetTicks-recallTicks)
		f.sight(&troop{at: at, kind: kind, owner: u.GetOwner(), power: kind.strength * left / (forgetTicks - recallTicks)})
	}
}

func (f *front) surveyTowns() {
	own := map[string]*pb.ProvinceEconomy{}
	for _, p := range f.view.GetEconomy().GetProvinces() {
		own[p.GetProvince()] = p
	}
	for _, x := range f.view.GetTowns() {
		at := placeAt(x.GetColumn(), x.GetRow())
		run := runAt(f.view.GetHexes(), at)
		t := &town{
			at: at, province: run.GetProvince(), owner: run.GetOwner(), visible: run.GetVisible(),
			holder: cmp.Or(run.GetOccupier(), run.GetOwner()),
		}
		t.refuge = t.holder == f.nation || slices.Contains(f.allies, t.holder)
		if p := own[t.province]; p != nil {
			t.capital = p.GetConnection() == pb.Connection_CONNECTION_CAPITAL
			t.fort = slices.ContainsFunc(p.GetBuildings(), func(b *pb.Building) bool {
				kind := f.rules.byKey[b.GetBuilding()]
				return kind != nil && kind.role == content.RoleFort
			})
			if t.capital && t.holder == f.nation {
				f.capital = t
			}
		} else if n, ok := f.rules.set.Nations.Get(t.owner); ok && string(n.Capital) == t.province {
			t.capital = true
		}
		if s := f.siege(t, f.nation); s != nil && !t.capital && int64(s.GetNeeded()) >= f.rules.siegeFort {
			t.fort = true // How long it takes tells.
		}
		f.towns = append(f.towns, t)
	}
}

// siege returns the siege of a town by a nation, or by anybody if it is empty, or nil.
func (f *front) siege(t *town, besieger string) *pb.Siege {
	for _, s := range f.view.GetSieges() {
		if s.GetProvince() == t.province && (besieger == "" || s.GetBesieger() == besieger) {
			return s
		}
	}
	return nil
}

// hostile reports whether a town is in the hands of an enemy.
func (f *front) hostile(t *town) bool { return slices.Contains(f.enemies, t.holder) }

func (f *front) ways(t *town) ways { return f.memory.atlas.to(t.at, f.rules) }

// travel is how many ticks a unit needs for a way of this cost.
func (t *troop) travel(cost int64) int64 { return cost * 10 * ticksPerMinute / t.kind.speed }

// near returns the units within some hexes of a place.
func (list force) near(p place, hexes int) force {
	var out force
	for _, t := range list {
		if t.at.distance(p) <= hexes {
			out = append(out, t)
		}
	}
	return out
}

// free returns the units of the nation about which nothing is decided yet.
func (list force) free() force {
	return slices.DeleteFunc(slices.Clone(list), func(t *troop) bool { return t.busy })
}

func (list force) take() {
	for _, t := range list {
		t.busy = true
	}
}

// nearest sorts units by what the way costs them, and leaves out those without one.
func (list force) nearest(w ways) force {
	list = slices.DeleteFunc(slices.Clone(list), func(t *troop) bool { _, ok := w[t.at]; return !ok })
	slices.SortFunc(list, func(a, b *troop) int {
		return cmp.Or(cmp.Compare(a.travel(w[a.at]), b.travel(w[b.at])), cmp.Compare(a.id, b.id))
	})
	return list
}

const (
	// sameAgain is how long the same order is not repeated for a unit, and another how long none is given that says
	// something else.
	sameAgain = 2 * ticksPerMinute
	another   = 10 * ticksPerSecond
)

// sent is the last order to a unit.
type sent struct {
	to     place
	attack bool
	tick   int64
}

// send orders units to a hex, all in one command, but only those that are neither there nor on their way.
func (f *front) send(units force, to place, attack bool) {
	var ids []uint64
	for _, t := range units {
		if f.needsOrder(t, to, attack) {
			ids = append(ids, t.id)
		}
	}
	if len(ids) == 0 {
		return
	}
	formation := pb.Formation_FORMATION_LOOSE
	if attack {
		formation = pb.Formation_FORMATION_TOGETHER
	}
	command := &pb.Command{Intention: &pb.Command_MoveUnits{MoveUnits: &pb.MoveUnits{
		Units: ids, Column: uint32(to.column()), Row: uint32(to.row()), Attack: attack, Formation: formation, //nolint:gosec // On the map.
	}}}
	if !f.give(command) {
		return
	}
	for _, id := range ids {
		f.memory.sent[id] = sent{to, attack, f.tick}
	}
}

func (f *front) needsOrder(t *troop, to place, attack bool) bool {
	switch t.order {
	case pb.OrderKind_ORDER_KIND_ATTACK_MOVE:
		if t.goal.distance(to) <= 1 && attack {
			return false
		}
	case pb.OrderKind_ORDER_KIND_MOVE:
		if t.goal.distance(to) <= 1 && !attack {
			return false
		}
	default:
		// Next to it is as good, unless an enemy is there too.
		if away := t.at.distance(to); away == 0 || away == 1 && (attack || len(f.foes.near(t.at, 2)) == 0) {
			return false
		}
	}
	last, ok := f.memory.sent[t.id]
	if !ok {
		return true
	}
	wait := int64(another)
	if last.to == to && last.attack == attack {
		wait = sameAgain
	}
	return f.tick-last.tick >= wait
}

// give adds a command, unless it was refused not long ago or there are too many.
func (f *front) give(c *pb.Command) bool {
	if len(f.commands) >= f.room || !f.memory.allows(orderKey(c), f.tick/ticksPerMinute) {
		return false
	}
	f.commands = append(f.commands, c)
	return true
}

// home returns the best refuge for a unit: the nearest one that is not lost, or nil.
func (f *front) home(t *troop) (best *town) {
	least := int64(0)
	for _, x := range f.towns {
		if !x.refuge || x.lost || x.at.distance(t.at)*100 > farthest {
			continue
		}
		if cost, ok := f.ways(x)[t.at]; ok && (best == nil || cost < least) {
			best, least = x, cost
		}
	}
	return best
}

// goHome sends units back that have nothing to do and are not at a refuge: scouts, an army that has given up, those
// whose town is lost, and those that were chased away.
func (f *front) goHome() {
	idle := f.troops.free()
	homes := map[*town]force{}
	var order []*town
	for _, t := range idle {
		if f.mandate.keep && !f.stranded(t) {
			continue
		}
		at := slices.IndexFunc(f.towns, func(x *town) bool { return x.refuge && !x.lost && x.at.distance(t.at) <= 2 })
		if at >= 0 && t.order == pb.OrderKind_ORDER_KIND_UNSPECIFIED {
			continue
		}
		going := slices.IndexFunc(f.towns, func(x *town) bool { return x.refuge && !x.lost && x.at.distance(t.goal) <= 2 })
		if going >= 0 && t.order == pb.OrderKind_ORDER_KIND_MOVE {
			continue
		}
		if x := f.home(t); x != nil {
			if homes[x] == nil {
				order = append(order, x)
			}
			homes[x] = append(homes[x], t)
		}
	}
	for _, x := range order {
		f.send(homes[x], x.at, false)
	}
}
