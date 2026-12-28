package military

import (
	"cmp"
	"errors"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A nation besieges a town by presence: at least one of its land units that is not routed stands on or next to
// the hex of the town, and it is hostile to whoever holds it. No command starts or ends a siege. See "Sieges" in
// docs/design/gameplay.md.
//
// How fast a siege goes follows only from what both sides can see: the holder of the town, whether it has a fort,
// and the types, hexes and quarters of strength of the units around it.

// Power is counted in hundredths of a quarter of a unit, and progress in hundredths of a tick.
const siegeScale = 100

// siegeRules are the balance numbers of sieges.
type siegeRules struct {
	// town, fort and capital are how long the siege of each takes at least.
	town, fort, capital kernel.Tick
	// decay is how many times as fast a siege without besiegers fades as it rose at the most.
	decay int64
	// wallsTown and wallsFort are the power that a town resists with on its own.
	wallsTown, wallsFort int64
	// A siege has the full pace, halfPace or quarterPace, or stands still, by the power of the besiegers in percent
	// of the defence, which is the walls and the garrison.
	fullRatio, halfRatio, quarterRatio, halfPace, quarterPace int64
	// artillery is the power of artillery against a fort, in percent.
	artillery int64
	// fortStrength is the strength that a fort strikes with.
	fortStrength kernel.Quantity
}

func newSiegeRules(number func(key string, least, most int64) int64) siegeRules {
	const longest = 10_000_000 // Ticks, more than three weeks.
	r := siegeRules{
		town:    kernel.Tick(number("siege_ticks_town", 1, longest)),
		fort:    kernel.Tick(number("siege_ticks_fort", 1, longest)),
		capital: kernel.Tick(number("siege_ticks_capital", 1, longest)),
		decay:   number("siege_decay", 1, 1000),
	}
	r.wallsTown = siegeScale * number("siege_walls_town", 1, 1000)
	r.wallsFort = siegeScale * number("siege_walls_fort", 1, 1000)
	r.quarterRatio = number("siege_ratio_quarter_pace", 1, 10_000)
	r.halfRatio = number("siege_ratio_half_pace", r.quarterRatio, 10_000)
	r.fullRatio = number("siege_ratio_full_pace", r.halfRatio, 10_000)
	r.quarterPace = number("siege_pace_quarter", 1, 100)
	r.halfPace = number("siege_pace_half", r.quarterPace, 100)
	r.artillery = number("matchup_artillery_fort", 1, maxMatchup)
	r.fortStrength = kernel.Quantity(number("fort_strength", 1, int64(world.MaxStrength)))
	return r
}

// pace returns by how much of a tick a siege rises, in percent, at most 100. It stands still while the garrison and
// relievers are at least as strong as the besiegers.
func (r *siegeRules) pace(besiegers, garrison int64, fortified bool) int64 {
	if besiegers <= garrison {
		return 0
	}
	walls := r.wallsTown
	if fortified {
		walls = r.wallsFort
	}
	switch ratio := besiegers * 100 / (walls + garrison); {
	case ratio >= r.fullRatio:
		return 100
	case ratio >= r.halfRatio:
		return r.halfPace
	case ratio >= r.quarterRatio:
		return r.quarterPace
	}
	return 0
}

// siege is how far one nation has got with one town.
type siege struct {
	province world.ProvinceID
	besieger world.NationID
	// progress is in hundredths of a tick. needed and pace are those of the last tick.
	progress int64
	needed   kernel.Tick
	pace     int64
}

func compareSieges(a, b siege) int {
	return cmp.Or(cmp.Compare(a.province, b.province), cmp.Compare(a.besieger, b.besieger))
}

// Sieges iterates over the sieges, by province and then besieger.
func (m *Military) Sieges() iter.Seq[world.Siege] {
	return func(yield func(world.Siege) bool) {
		for _, s := range m.sieges {
			x := world.Siege{
				Province: s.province, Besieger: s.besieger, Progress: kernel.Tick(s.progress / siegeScale),
				Needed: s.needed, Pace: int(s.pace),
			}
			if !yield(x) {
				return
			}
		}
	}
}

// Besieged reports whether anybody besieges a town.
func (m *Military) Besieged(id world.ProvinceID) bool {
	return slices.ContainsFunc(m.sieges, func(s siege) bool { return s.province == id })
}

// EndSieges forgets the sieges of a town and the blockades of its harbour.
func (m *Military) EndSieges(id world.ProvinceID) {
	m.endBlockades(func(b blockade) bool { return b.province == id })
	m.sieges = slices.DeleteFunc(m.sieges, func(s siege) bool { return s.province == id })
}

// EndSiegesBy forgets the sieges and blockades that a nation lays, which has lost the game.
func (m *Military) EndSiegesBy(nation world.NationID) {
	m.endBlockades(func(b blockade) bool { return b.blockader == nation })
	m.sieges = slices.DeleteFunc(m.sieges, func(s siege) bool { return s.besieger == nation })
}

// EndHostilities ends what two nations that make peace do against each other: the sieges of the towns that
// one of them holds by the other, the blockades of its harbours, and the orders to attack a unit of the other. Call it while the occupations of
// the war still are.
func (m *Military) EndHostilities(w *world.World, a, b world.NationID) {
	between := func(x, y world.NationID) bool { return x == a && y == b || x == b && y == a }
	m.sieges = slices.DeleteFunc(m.sieges, func(s siege) bool {
		p, _ := w.Province(s.province)
		return between(s.besieger, p.Holder())
	})
	m.endBlockades(func(b blockade) bool {
		p, _ := w.Province(b.province)
		return between(b.blockader, p.Owner)
	})
	var units []world.UnitID
	for i := range m.marches {
		if x := &m.marches[i]; x.kind == world.OrderAttack && between(x.owner, x.enemyOwner) {
			units = append(units, x.unit)
		}
	}
	for _, u := range units {
		m.Halt(u)
	}
}

// townsAt returns for each hex the towns on it and next to it, for lookup only. Geography never changes, so this
// is done once.
func townsAt(w *world.World) map[world.Hex][]world.ProvinceID {
	near := map[world.Hex][]world.ProvinceID{}
	for t := range w.Towns() {
		for _, h := range append(t.Hex.Neighbours(), t.Hex) {
			near[h] = append(near[h], t.Province)
		}
	}
	return near
}

// presence is the land units of one nation on and next to one town.
type presence struct {
	province world.ProvinceID
	nation   world.NationID
	// quarters is how many quarters of their strength are left, and guns those of the artillery among them.
	quarters, guns int64
}

func comparePresences(a, b presence) int {
	if a.province != b.province {
		return cmp.Compare(a.province, b.province)
	}
	return cmp.Compare(a.nation, b.nation)
}

// presences returns who stands at which town, by province and then nation. Routed units, ships and who is aboard
// them do not count.
func (m *Military) presences(w *world.World) []presence {
	var list []presence
	marches := m.marches // Those of the units that are still to come. Both are in the order of the IDs.
	last, kind, ok := "", 0, false
	for u := range w.Units() {
		near := m.rules.towns[u.Hex]
		if len(near) == 0 || u.Carrier != 0 {
			continue
		}
		if u.Type != last { // Units of one type often follow each other.
			last = u.Type
			kind, ok = m.rules.find(u.Type)
		}
		for len(marches) > 0 && marches[0].unit < u.ID {
			marches = marches[1:]
		}
		routed := len(marches) > 0 && marches[0].unit == u.ID && marches[0].routed
		if !ok || m.rules.units[kind].naval || routed {
			continue
		}
		quarters, guns := int64(u.Quarters()), int64(0)
		if m.rules.units[kind].class == content.ClassArtillery {
			guns = quarters
		}
		for _, id := range near {
			at, found := slices.BinarySearchFunc(list, presence{province: id, nation: u.Owner}, comparePresences) // It stays short.
			if !found {
				list = slices.Insert(list, at, presence{province: id, nation: u.Owner})
			}
			list[at].quarters += quarters
			list[at].guns += guns
		}
	}
	return list
}

// fall is a town whose time is up.
type fall struct {
	province world.ProvinceID
	winner   world.NationID
}

// Besiege runs one tick of every siege. It comes after combat.
//
// A siege rises by at most one tick in each tick, however strong the besiegers, so no town falls sooner than after
// the time that it needs. When it falls, the besieger is the occupier, or the occupation ends if it is the owner,
// every siege of the town is forgotten, and the units of the former holder on its hex rout. Of several besiegers
// whose time is up in the same tick, the town goes to the one with the most power at it, and of equal ones to the
// nation with the lowest ID.
func (m *Military) Besiege(w *world.World, sight Sight, tick kernel.Tick) error {
	if len(m.sieges) == 0 && (sight.Hostile == nil || sight.Peaceful) { // No war, so nothing to do.
		return nil
	}
	present, old := m.presences(w), m.sieges
	var next []siege
	var falls []fall
	for len(present) > 0 || len(old) > 0 {
		var id world.ProvinceID
		switch {
		case len(present) == 0:
			id = old[0].province
		case len(old) == 0:
			id = present[0].province
		default:
			id = min(present[0].province, old[0].province)
		}
		here := 0
		for here < len(present) && present[here].province == id {
			here++
		}
		known := 0
		for known < len(old) && old[known].province == id {
			known++
		}
		sieges, winner := m.besiegeTown(w, sight, id, present[:here], old[:known])
		if winner != 0 {
			falls = append(falls, fall{id, winner})
		} else {
			next = append(next, sieges...)
		}
		present, old = present[here:], old[known:]
	}
	m.sieges = next
	return m.surrender(w, sight, falls, tick)
}

// besiegeTown returns the sieges of one town after a tick, and the nation that it falls to, or 0.
func (m *Military) besiegeTown(
	w *world.World, sight Sight, id world.ProvinceID, present []presence, old []siege,
) (next []siege, winner world.NationID) {
	p, _ := w.Province(id)
	holder := p.Holder()
	if holder == 0 {
		return nil, 0 // Nobody holds it.
	}
	rules := &m.rules.siege
	fortified := sight.Fortified != nil && sight.Fortified(id)
	allied := func(nation world.NationID) bool {
		return nation == holder || sight.Allied != nil && sight.Allied(holder, nation)
	}
	garrison := int64(0)
	for _, x := range present {
		if allied(x.nation) {
			garrison += siegeScale * x.quarters
		}
	}
	rise := map[world.NationID]int64{} // The pace of each nation that besieges now. For lookup only.
	power := map[world.NationID]int64{}
	var nations []world.NationID
	for _, x := range present {
		if allied(x.nation) || !sight.hostile(x.nation, holder) {
			continue
		}
		strength := siegeScale * x.quarters
		if fortified {
			strength += x.guns * (rules.artillery - siegeScale)
		}
		power[x.nation], rise[x.nation] = strength, rules.pace(strength, garrison, fortified)
		nations = append(nations, x.nation)
	}
	for _, s := range old {
		if !slices.Contains(nations, s.besieger) && s.besieger != holder {
			nations = append(nations, s.besieger)
		}
	}
	slices.Sort(nations)
	for _, nation := range nations {
		s := siege{province: id, besieger: nation}
		at, started := slices.BinarySearchFunc(old, s, compareSieges)
		if started {
			s = old[at]
		}
		s.needed = m.needed(w, p, nation, fortified)
		full := siegeScale * int64(s.needed)
		pace, here := rise[nation]
		switch {
		case !here:
			s.pace = 0
			if s.progress -= siegeScale * rules.decay; s.progress <= 0 {
				continue
			}
		case !started: // A siege begins with nothing done, so that it takes the whole time.
			s.pace = pace
		default:
			s.pace = pace
			s.progress = min(s.progress+pace, full)
			if s.progress >= full && pace > 0 && (winner == 0 || power[nation] > power[winner]) {
				winner = nation
			}
		}
		next = append(next, s)
	}
	return next, winner
}

// needed returns how long a nation has to besiege the town of a province.
func (m *Military) needed(w *world.World, p world.Province, besieger world.NationID, fortified bool) kernel.Tick {
	rules := &m.rules.siege
	if p.Occupier != 0 && besieger == p.Owner {
		return rules.town // Taking back an own town.
	}
	if owner, _ := w.Nation(p.Owner); p.Occupier == 0 && owner.Capital == p.ID {
		return rules.capital
	}
	if fortified {
		return rules.fort
	}
	return rules.town
}

// surrender hands fallen towns to those that took them.
func (m *Military) surrender(w *world.World, sight Sight, falls []fall, tick kernel.Tick) error {
	if len(falls) == 0 {
		return nil
	}
	routing := map[world.Hex]world.NationID{} // The former holder of each fallen town. For lookup only.
	for _, f := range falls {
		p, _ := w.Province(f.province)
		town, _ := w.Town(p.Town)
		routing[town.Hex] = p.Holder()
		// Whoever takes a town from its occupier without being at war with the owner gives it back.
		occupier := f.winner
		if occupier == p.Owner || p.Occupier != 0 && !sight.hostile(occupier, p.Owner) {
			occupier = 0
		}
		if err := w.Occupy(f.province, occupier, tick); err != nil {
			return err
		}
	}
	for u := range w.Units() {
		if holder, ok := routing[u.Hex]; !ok || u.Owner != holder || !m.rules.military(u.Type) {
			continue
		}
		if err := w.SetMorale(u.ID, 0); err != nil {
			return err
		}
		u.Morale = 0
		m.rout(u)
	}
	return nil
}

// StateSieges codes the sieges, which version 8 of the state added. It is not a part of [Military.State], so that
// the parts before it keep their places.
func (m *Military) StateSieges(c *kernel.Coder) {
	kernel.CodeList(c, &m.sieges, func(c *kernel.Coder, s *siege) {
		kernel.CodeInt(c, &s.province)
		kernel.CodeInt(c, &s.besieger)
		kernel.CodeInt(c, &s.progress)
		kernel.CodeInt(c, &s.needed)
		kernel.CodeInt(c, &s.pace)
	})
}

func (m *Military) validateSieges(w *world.World) error {
	for i, s := range m.sieges {
		p, ok := w.Province(s.province)
		_, known := w.Nation(s.besieger)
		switch {
		case i > 0 && compareSieges(m.sieges[i-1], s) >= 0:
			return errors.New("sieges out of order")
		case !ok || p.Sea || p.Holder() == 0 || !known || p.Holder() == s.besieger:
			return errors.New("a siege that nobody can lay")
		case s.needed <= 0 || s.progress < 0 || s.pace < 0 || s.pace > 100:
			return errors.New("a siege with impossible progress")
		}
	}
	return nil
}

// fortStrikes returns the strikes of the forts: each strikes one hostile unit on or next to the hex of its town
// that its holder sees, chosen like the target of a unit. Nothing harms a fort.
func (t *turn) fortStrikes(foes [][]foe) []strike {
	if foes == nil || t.sight.Fortified == nil {
		return nil
	}
	var list []strike
	for p := range t.w.Provinces() {
		holder := p.Holder()
		if p.Sea || holder == 0 || foes[holder-1] == nil || !t.sight.Fortified(p.ID) {
			continue
		}
		town, _ := t.w.Town(p.Town)
		strength := t.rules.siege.fortStrength
		fort := world.Unit{
			Owner: holder, Hex: town.Hex, Strength: strength, FullStrength: strength, Morale: world.FullMorale,
		}
		if best, matchup := choose(town.Hex, 0, t.rules.fort, reachable(nil, town.Hex, foes[holder-1])); matchup > 0 {
			list = append(list, strike{from: &fort, at: best.unit, matchup: matchup, supply: 100, fort: true})
		}
	}
	return list
}
