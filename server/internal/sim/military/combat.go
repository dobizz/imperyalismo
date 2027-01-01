package military

import (
	"cmp"
	"encoding/binary"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	// RoundTicks is how many ticks pass between two rounds of combat.
	RoundTicks = 5
	// ChanceStream is the name of the random stream for [Military.SetChance].
	ChanceStream = "military/chance"
	chanceSize   = 32
	// maxMatchup and maxDamage keep the product in [combatRules.hit] well within 64 bits.
	maxMatchup, maxDamage = 1000, 1000
)

// combatRules are the balance numbers of combat. All but rate are in percent. rate is in thousandths.
type combatRules struct {
	rate, spread, leastStrength, leastMorale, moraleLoss int64
	cover                                                [world.TerrainCount]int64
}

func newCombatRules(number func(key string, least, most int64) int64) combatRules {
	r := combatRules{
		rate: number("combat_damage", 1, maxDamage), spread: number("combat_spread", 0, 99),
		leastStrength: number("combat_least_strength", 1, 100), leastMorale: number("combat_least_morale", 1, 100),
		moraleLoss: number("combat_morale_loss", 0, 1000),
	}
	for terrain := world.Plains; terrain < world.TerrainCount; terrain++ {
		r.cover[terrain] = number("combat_cover_"+terrain.String(), 1, 100)
	}
	return r
}

// match fills in the matchups. A pair without a number is 100, but land units and ships harm each other only
// if there is a number for it. Merchant ships harm nobody, and forts harm every unit.
func (r *rules) match(set *content.Set) {
	r.fort = make([]int64, len(r.units))
	for i, b := range r.units {
		r.fort[i] = 100
		if p, ok := set.Balance.Get(content.MatchupPrefix + content.MatchupFort + "_" + b.class); ok {
			r.fort[i] = min(p.Value, maxMatchup)
		}
	}
	for i := range r.units {
		a := &r.units[i]
		a.against = make([]int64, len(r.units))
		if a.class == content.ClassTransport {
			continue
		}
		for j, b := range r.units {
			p, ok := set.Balance.Get(content.MatchupPrefix + a.class + "_" + b.class)
			switch {
			case ok:
				a.against[j] = min(p.Value, maxMatchup)
			case a.naval == b.naval:
				a.against[j] = 100
			}
		}
	}
}

// hit returns what a unit takes from a strike, at least 1. All but the two units is in percent: the matchup,
// what the terrain lets through, the supply of the striker and its luck.
func (r *combatRules) hit(striker world.Unit, matchup, cover, supply, luck int64) kernel.Quantity {
	full, morale := int64(striker.FullStrength), int64(striker.Morale)
	power := (r.leastStrength*full + (100-r.leastStrength)*int64(striker.Strength)) / 100
	power = power * (r.leastMorale*int64(world.FullMorale) + (100-r.leastMorale)*morale) / (100 * int64(world.FullMorale))
	// At most 10^6 * 10^3 * 10^3 * 10^2 * 10^2 * 200.
	return kernel.Quantity(max(1, power*matchup*r.rate*cover*supply*luck/100_000_000_000))
}

// demoralized returns the morale of a unit after it has lost some of its strength.
func (r *combatRules) demoralized(u world.Unit, lost kernel.Quantity) kernel.Quantity {
	full := 100 * int64(u.FullStrength)
	loss := (int64(lost)*int64(world.FullMorale)*r.moraleLoss + full - 1) / full
	return max(0, u.Morale-kernel.Quantity(loss))
}

// SetChance draws the secret that the luck of combat comes from. Call it once for a new match.
//
// No strike draws from a shared sequence. If it did, a player could tell from the luck of its own units that
// others fight elsewhere. Instead the luck of each strike follows from this secret, the tick, the hexes and the
// nations: see [turn.luck].
func (m *Military) SetChance(random *kernel.Stream) error {
	for i := 0; i < chanceSize; i += 4 {
		word, err := random.Int64N(1 << 32)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint32(m.chance[i:], uint32(word)) //nolint:gosec // Below 2^32.
	}
	return nil
}

// SetChanceFrom is SetChance for a match from before there was combat, whose seed nobody knows any more. The hash
// of its state is as secret, and always the same.
func (m *Military) SetChanceFrom(hash kernel.Hash) { m.chance = hash }

// HasChance reports whether the military has its secret.
func (m *Military) HasChance() bool { return m.chance != [chanceSize]byte{} }

// CodeChance codes what version 5 added to the military. It is not a part of [Military.State], so that the parts
// before it keep their places.
func (m *Military) CodeChance(c *kernel.Coder) { c.Fixed(m.chance[:]) }

// AddUnit puts a new unit of a nation on a hex, as strong as its technologies make it. A technology that is
// learned later changes only units that are made after that.
func (m *Military) AddUnit(w *world.World, owner world.NationID, unitType string, at world.Hex) (world.UnitID, error) {
	id, err := w.AddUnit(owner, unitType, at)
	if err != nil {
		return 0, err
	}
	if kind, ok := m.rules.find(unitType); ok {
		return id, w.SetFullStrength(id, kernel.Quantity(m.rulesOf(owner).units[kind].strength))
	}
	return id, nil
}

// Refresh gives every military unit the strength of a new one. It is for a match from before units had any.
func (m *Military) Refresh(w *world.World) error {
	for u := range w.Units() {
		if kind, ok := m.rules.find(u.Type); ok {
			if err := w.SetFullStrength(u.ID, kernel.Quantity(m.rulesOf(u.Owner).units[kind].strength)); err != nil {
				return err
			}
		}
	}
	return nil
}

// foe is a hostile unit that a nation sees.
type foe struct {
	unit   *world.Unit // As it was before the round.
	at     int         // The index of its hex.
	number uint64      // As in [world.Contact].
	kind   int
}

// strike is one unit that strikes another in a round.
type strike struct {
	from, at *world.Unit // As they were before the round.
	matchup  int64
	// supply is what the striker deals because of its supply, in percent.
	supply int64
	// fort is set if the striker is no unit but a fort.
	fort bool
}

// Fight runs one tick of combat, which does something in every fifth. Each unit that fights strikes one hostile
// unit on its own hex or next to it, if its nation has seen that one since the end of the tick before, and each
// fort does the same from its town. What
// everybody loses is worked out from the state before the round, so no order of units or nations matters.
func (m *Military) Fight(w *world.World, sight Sight, tick kernel.Tick) error {
	if tick%RoundTicks != 0 || sight.Hostile == nil || sight.Peaceful || sight.Targets == nil {
		return nil
	}
	t := m.turn(w, sight, tick)
	fighters := t.fighters()
	foes := t.foes(fighters)
	strikes := t.strikes(fighters, foes)
	m.struck = make([]Strike, 0, len(strikes))
	for _, s := range strikes {
		m.struck = append(m.struck, Strike{s.from.ID, s.at.ID})
	}
	strikes = append(strikes, t.fortStrikes(foes)...)
	lost, err := t.losses(strikes)
	if err != nil {
		return err
	}
	m.felled = t.felled(strikes, lost, foes)
	slices.SortFunc(strikes, func(a, b strike) int { return cmp.Compare(a.at.ID, b.at.ID) })
	strikes = slices.CompactFunc(strikes, func(a, b strike) bool { return a.at.ID == b.at.ID })
	for _, s := range strikes {
		if err := m.harm(w, *s.at, lost[s.at.ID]); err != nil {
			return err
		}
	}
	return nil
}

// Strike is a unit that struck another in a round.
type Strike struct{ Unit, Target world.UnitID }

// TakeStrikes returns who struck whom in the last round, by the unit that struck, and forgets it. Each unit strikes once. The
// strikes of forts are not among them.
//
// This is secret: whoever passes it on decides who may know of which strike.
func (m *Military) TakeStrikes() []Strike {
	list := m.struck
	m.struck = nil
	return list
}

// Felled is a unit that fell in a round, and one nation that struck it then. If several did, there is one for each.
type Felled struct {
	Unit world.UnitID
	// Type and Owner are those of the unit.
	Type  string
	Owner world.NationID
	By    world.NationID
}

// TakeFelled returns the units that fell since the last call, by unit and then the nation that struck, and forgets them.
// It leaves out a nation if the owner of the unit saw nothing of what struck for it, so that nobody can learn from it
// who that was.
func (m *Military) TakeFelled() []Felled {
	list := m.felled
	m.felled = nil
	return list
}

// felled returns who brings down which unit in a round.
func (t *turn) felled(strikes []strike, lost map[world.UnitID]kernel.Quantity, foes [][]foe) []Felled {
	var list []Felled
	for _, s := range strikes {
		if lost[s.at.ID] >= s.at.Strength && t.witnessed(s, foes[s.at.Owner-1]) {
			list = append(list, Felled{s.at.ID, s.at.Type, s.at.Owner, s.from.Owner})
		}
	}
	slices.SortFunc(list, func(a, b Felled) int { return cmp.Or(cmp.Compare(a.Unit, b.Unit), cmp.Compare(a.By, b.By)) })
	return slices.Compact(list)
}

// witnessed reports whether the owner of a unit knows whose strike it is: it sees the unit that strikes, among the
// foes that it sees, or knows who holds the town of the fort.
func (t *turn) witnessed(s strike, seen []foe) bool {
	if !s.fort {
		return slices.ContainsFunc(seen, func(f foe) bool { return f.unit == s.from })
	}
	if t.sight.Owner == nil || t.sight.Occupier == nil {
		return false
	}
	province := t.w.Tile(s.from.Hex).Province
	holder := t.sight.Occupier(s.at.Owner, province)
	if holder == 0 {
		holder, _ = t.sight.Owner(s.at.Owner, province)
	}
	return holder == s.from.Owner
}

// harm takes strength and morale from a unit. One that has no strength left is gone, and its people with it.
// Whoever guards or attacks it notices in the next tick, as with any unit that goes.
func (m *Military) harm(w *world.World, u world.Unit, lost kernel.Quantity) error {
	if lost >= u.Strength {
		return m.remove(w, u.ID, Fell)
	}
	if err := w.SetStrength(u.ID, u.Strength-lost); err != nil {
		return err
	}
	morale := m.rules.combat.demoralized(u, lost)
	if err := w.SetMorale(u.ID, morale); err != nil {
		return err
	}
	m.obtain(u).unrest = m.rules.unrest
	u.Morale = morale
	m.rout(u)
	return nil
}

// fighter is a military unit that can take part in a round.
type fighter struct {
	unit world.Unit
	kind int
}

// fighters returns the military units that are not aboard a ship, in ID order. It is nil if no nation has an enemy,
// and costs nearly nothing then. All nations share it, so that a round reads each unit only once.
func (t *turn) fighters() []fighter {
	enemies := false
	for n := range t.ready {
		enemies = enemies || t.hasEnemies(world.NationID(n+1)) //nolint:gosec // At most the number of nations.
	}
	if !enemies {
		return nil
	}
	var list []fighter
	for u := range t.w.Units() {
		if u.Carrier != 0 { // One that has boarded in this tick is out of reach already.
			continue
		}
		if kind, ok := t.rules.find(u.Type); ok {
			list = append(list, fighter{u, kind})
		}
	}
	return list
}

// foes returns the hostile units that each nation sees, by nation ID less 1, sorted by hex. It is nil if there are
// none.
func (t *turn) foes(fighters []fighter) [][]foe {
	if len(fighters) == 0 {
		return nil
	}
	var all [][]foe
	for n := range t.ready {
		id := world.NationID(n + 1) //nolint:gosec // At most the number of nations.
		if !t.hasEnemies(id) {
			continue
		}
		var foes []foe
		i := 0
		for unit, c := range t.sight.Targets(id) { // In ID order, like the fighters.
			for i < len(fighters) && fighters[i].unit.ID < unit {
				i++
			}
			// It is not there if it was disbanded in this tick.
			if i < len(fighters) && fighters[i].unit.ID == unit && t.sight.hostile(id, c.Owner) {
				f := &fighters[i]
				foes = append(foes, foe{&f.unit, index(f.unit.Hex), c.Number, f.kind})
			}
		}
		if len(foes) == 0 {
			continue
		}
		slices.SortFunc(foes, func(a, b foe) int {
			if a.at != b.at {
				return a.at - b.at
			}
			return cmp.Compare(a.number, b.number)
		})
		if all == nil {
			all = make([][]foe, len(t.ready))
		}
		all[n] = foes
	}
	return all
}

// strikes returns who strikes whom, in the order of the IDs of those that strike.
func (t *turn) strikes(fighters []fighter, foes [][]foe) []strike {
	if foes == nil {
		return nil
	}
	var list []strike
	var near []foe // Used again for each unit.
	i := 0
	for f := range fighters {
		u := &fighters[f].unit
		if near = reachable(near[:0], u.Hex, foes[u.Owner-1]); len(near) == 0 {
			continue
		}
		for i < len(t.marches) && t.marches[i].unit < u.ID {
			i++
		}
		enemy := uint64(0)
		if i < len(t.marches) && t.marches[i].unit == u.ID {
			if t.marches[i].kind == world.OrderMove || t.marches[i].routed {
				continue // It ignores everybody.
			}
			enemy = t.marches[i].enemy
		}
		if best, matchup := choose(u.Hex, enemy, t.rules.units[fighters[f].kind].against, near); matchup > 0 {
			list = append(list, strike{from: u, at: best.unit, matchup: matchup, supply: t.fighting(u.ID)})
		}
	}
	return list
}

// reachable appends the foes on a hex and next to it to near. They must be sorted by hex.
func reachable(near []foe, h world.Hex, foes []foe) []foe {
	if len(foes) == 0 {
		return near
	}
	for _, n := range append(h.Neighbours(), h) {
		place := index(n)
		at, _ := slices.BinarySearchFunc(foes, place, func(f foe, i int) int { return cmp.Compare(f.at, i) })
		for ; at < len(foes) && foes[at].at == place; at++ {
			near = append(near, foes[at])
		}
	}
	return near
}

// choose returns the foe that a unit on a hex strikes and the matchup, which is 0 if it can harm none. It is the one that
// the unit goes after, if that is there. Otherwise it is the one that it is strongest against, then the one with
// the fewest quarters of its strength left, the nearest, the one furthest north and then west, and the one that
// its nation saw first. The nation sees all of that.
func choose(from world.Hex, enemy uint64, against []int64, near []foe) (best foe, matchup int64) {
	for _, f := range near {
		against := against[f.kind]
		if against == 0 {
			continue
		}
		if f.number == enemy {
			return f, against
		}
		if matchup == 0 || cmp.Or(
			cmp.Compare(matchup, against),
			cmp.Compare(f.unit.Quarters(), best.unit.Quarters()),
			cmp.Compare(from.Distance(f.unit.Hex), from.Distance(best.unit.Hex)),
			cmp.Compare(f.at, best.at),
			cmp.Compare(f.number, best.number),
		) < 0 {
			best, matchup = f, against
		}
	}
	return best, matchup
}

// losses returns the strength that each unit loses in a round. The map is for lookup only.
//
// The strikes are put in an order that says nothing about server IDs, except between units that are the same in
// all that counts, and those from one hex and nation to another share a stream of random numbers.
func (t *turn) losses(strikes []strike) (map[world.UnitID]kernel.Quantity, error) {
	slices.SortFunc(strikes, func(a, b strike) int {
		return cmp.Or(comparePlaces(a, b), compareUnits(a.from, b.from), cmp.Compare(a.supply, b.supply),
			compareUnits(a.at, b.at), cmp.Compare(a.from.ID, b.from.ID))
	})
	lost := map[world.UnitID]kernel.Quantity{}
	rules := &t.rules.combat
	var luck *kernel.Stream
	for i, s := range strikes {
		if i == 0 || comparePlaces(strikes[i-1], s) != 0 {
			var err error
			if luck, err = t.luck(s); err != nil {
				return nil, err
			}
		}
		drawn, err := luck.Int64N(2*rules.spread + 1)
		if err != nil {
			return nil, err
		}
		lost[s.at.ID] += rules.hit(*s.from, s.matchup, t.cover(s.at), s.supply, 100-rules.spread+drawn)
	}
	return lost, nil
}

// comparePlaces is 0 for strikes from one hex and nation to another.
func comparePlaces(a, b strike) int {
	return cmp.Or(
		cmp.Compare(index(a.from.Hex), index(b.from.Hex)), cmp.Compare(a.from.Owner, b.from.Owner),
		cmp.Compare(index(a.at.Hex), index(b.at.Hex)), cmp.Compare(a.at.Owner, b.at.Owner), compareBool(a.fort, b.fort),
	)
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// compareUnits compares all that counts in combat.
func compareUnits(a, b *world.Unit) int {
	return cmp.Or(
		cmp.Compare(a.Type, b.Type), cmp.Compare(a.Strength, b.Strength),
		cmp.Compare(a.FullStrength, b.FullStrength), cmp.Compare(a.Morale, b.Morale),
	)
}

// luck returns the random numbers for the strikes from one hex and nation to another in this tick. Nothing that
// happens anywhere else changes them.
func (t *turn) luck(s strike) (*kernel.Stream, error) {
	var name []byte
	for _, part := range [5]uint64{
		uint64(t.tick),                                                                               //nolint:gosec // Never negative.
		uint64(index(s.from.Hex)), uint64(s.from.Owner), uint64(index(s.at.Hex)), uint64(s.at.Owner), //nolint:gosec // The same.
	} {
		name = binary.BigEndian.AppendUint64(name, part)
	}
	if s.fort { // A fort has luck of its own.
		name = append(name, 1)
	}
	return kernel.NewStream(t.chance[:], string(name))
}

// cover returns the percentage of the damage that the terrain lets through to a unit. It helps only one that
// stands and goes after nobody.
func (t *turn) cover(u *world.Unit) int64 {
	if x := t.find(u.ID); x != nil && (x.going() || x.enemy != 0) {
		return 100
	}
	return t.rules.combat.cover[t.w.Tile(u.Hex).Terrain]
}
