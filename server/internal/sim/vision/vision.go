package vision

import (
	"iter"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// hexCount is the number of hexes on the map. Tables with an entry for each hex are read row by row
// from the north, each from west to east.
const hexCount = world.Width * world.Height

// Level is how well a nation knows a hex.
type Level uint8

// The levels. The zero value is the one that gives nothing away.
const (
	Unexplored Level = iota
	// Explored hexes were visible before. The nation knows what it saw then.
	Explored
	Visible
)

// Params says how far things see, in steps. The numbers come from the content, never from code. All
// must stay the same for the same input throughout a match, because only changes are looked at.
//
// A range of 0 is the hex itself. Lower numbers count as 0, so a nation always sees all it owns.
type Params struct {
	// Unit returns the range of a unit. It is called for every unit in every tick, and may depend
	// only on the match state. A unit whose range changes is noticed in the next update.
	Unit func(world.Unit) int
	// Town is the range from the town of an owned province.
	Town int
	// Province is how far a nation sees past the edge of an owned province.
	Province int
	// Watched gives the provinces that nations see besides, sorted by nation and then province, each once. It may
	// be nil. It is called in every update.
	Watched iter.Seq[world.Watch]
	// Allies gives a bit for each nation that shares its sight with a nation, which must be mutual. It may be nil. It is
	// called for every nation in every update. See sharing.go.
	Allies func(world.NationID) uint64
}

// Vision holds what every nation in a match sees and has seen. Create it with [New]. It is not safe
// for concurrent use.
type Vision struct {
	world  *world.World
	params Params
	tiles  [][]int32 // By province ID: its hexes.
	// townHexes holds the hex of the town of each province, by ID, or -1. townAt holds for each hex the province
	// whose town is on it, or 0.
	townHexes []int32
	townAt    []world.ProvinceID
	areas     [][]int32 // By province ID: the hexes that its owner sees. Empty at sea.
	nations   []*sight  // By nation ID. Nil where there is no nation, such as at 0.
	names     *names
	secret    Secret
	issuer    *issuer

	// The state of the world at the last update.
	tick  kernel.Tick
	state state

	spare state // The one before that. Only its memory is used again.
	gone  []departure
	disc  []int32
	stand standing
	fresh []int32
	// settled is set if each unit has the same position in the list as at the last update. Then moved has the positions of
	// those with another hex, owner or carrier.
	settled bool
	moved   []int32
	diff    differ

	// books is empty until Follow. The revisions are those that the views were made from.
	books                           Books
	economyRevision, ledgerRevision uint64
	armiesRevision                  uint64
	// ownersRevision counts the changes of owners and occupiers.
	ownersRevision    uint64
	marketRevision    uint64
	technologySource  technologySource
	espionageRevision uint64
	embassyRevision   uint64
	contractRevision  contractRevision
	standingRevision  uint64
	// dutyRevision is one more than that of the duties, or 0 before they were read.
	dutyRevision uint64
	// relationRevision and treatyRevision are the same for relations and for treaties.
	relationRevision, treatyRevision uint64
	// peaceRevision is the same for the points of wars and the conferences.
	peaceRevision uint64
	// minorRevision is the same for minor nations.
	minorRevision uint64
	// vassalages is what all views say about vassals, or nil if there are none, and vassalRevision like the others.
	vassalages     *pb.Vassalages
	vassalRevision uint64
	// congressRevision is the same for the Congress.
	congressRevision uint64
	// eventRevision is the same for the historical events.
	eventRevision uint64
	// eliminated is what all views say about those that have lost the game.
	eliminated []*pb.EliminatedNation
	// scoreboard is what all views say about the scores, or nil in the first hours, and scoreboardFalls how many nations
	// had lost when it was made.
	scoreboard      *pb.Scoreboard
	scoreboardFalls int

	// struckAt is the tick of the last round of combat, whose strikes the nations have in sight.strikes, and ended lists the
	// units that went a short while ago, by tick. Only feeds use them, and they are no part of the state. See fights.go.
	struckAt kernel.Tick
	ended    []ending
}

// state is the part of a world that vision depends on.
type state struct {
	units  []source         // In ID order.
	owners []world.NationID // By province ID.
	// occupiers holds who occupies each town, by province ID.
	occupiers []world.NationID
	// watched holds the provinces that nations see only because of a spy, sorted.
	watched []world.Watch
	// allies holds a bit for each ally of each nation, by ID.
	allies []uint64
}

// source is a unit as something that sees.
type source struct {
	world.Unit
	index  int32 // Of its hex.
	radius int
	// next is the index of its hex in the state after this one, or -1 if it is gone or there is no
	// later state yet.
	next int32
	// previous is its position in the list of units in the state before this one, or -1.
	previous int32
	// step is the step that the unit is on, and route the hexes that it still has to enter, which starts
	// with that of the step. Both are zero for a unit that stands. See [Vision.readMarches].
	leg   leg
	route []world.Hex
	// order is what the unit was told to do. See [Vision.readOrders].
	order world.Order
	// supply is how short of supply the unit is. See [Vision.readSupply].
	supply world.SupplyStage
	// dry is set if it lacks another good than food.
	dry bool
}

func (u *source) disc() disc { return disc{u.Hex, u.radius} }

// departure is a unit that no longer sees from its old place.
type departure struct {
	source
	// now is what its owner sees from its new place, if stays is true.
	now   disc
	stays bool
}

func (u *source) seen() seenUnit { return seenUnit{u.Owner, u.Type} }

// sight is what one nation sees and has seen.
type sight struct {
	// minor is set for a minor nation. It fights by what it sees, but no part of a view besides the map is made for it.
	minor bool
	// eyes counts the units, provinces and towns of the nation that see each hex. It is what allies share.
	eyes []uint32
	// lit and unlit list the hexes that this update adds to those that the nation sees by its eyes, and takes away.
	lit, unlit []int32
	// before and after list all of them before and after an update that ends or begins an alliance of the nation.
	before, after []int32
	// sources counts who shows each hex to the nation: its eyes, those of each ally, and each spy, all as one. A hex
	// is visible while it is not 0.
	sources []uint32
	// shifted is set if other hexes are visible than when the units got their serial numbers.
	shifted bool
	// lastSeen is one more than the tick at which an explored hex was last visible. It is 0 for
	// hexes that are visible or unexplored. Protocol messages have 32 bits for ticks as well.
	lastSeen []uint32
	// lastOwner is who owned the province of an explored hex then. It is 0 wherever lastSeen is.
	lastOwner []world.NationID
	// lastOccupier holds who occupied the town on an explored hex then, if anybody did. It is for lookup only.
	lastOccupier map[int32]world.NationID
	// lastUnits holds the foreign units that stood on explored hexes then, by the index of the hex.
	// Look things up in it, but never let its order matter: see darkWithUnits.
	lastUnits map[int32][]seenUnit
	// dark lists the hexes that this update hides.
	dark []int32
	// serials has a number for each unit in the state, by its position there: see [issuer]. It is 0
	// for a unit that the nation does not see.
	serials      []uint64
	spareSerials []uint64 // Only its memory is used again.
	issued       uint64   // The last number given.

	// holders is what the nation knows of who holds each province, by ID. See holders.go. stale lists those that have
	// to be looked at again, and lands counts how often the answer was another one. provinceAt is that of each hex.
	holders    []holder
	stale      []world.ProvinceID
	lands      uint64
	provinceAt []world.ProvinceID

	// known counts the hexes that are visible or explored.
	known int
	log   changeLog
	// towns are the ones on them, made when it knew townsKnown hexes. Views share it, so it never changes. Use
	// [Vision.knownTowns].
	towns      []*pb.Town
	townsKnown int
	// economy is the nation's own, or nil before Follow. Feeds and views share it, so it never changes.
	economy *pb.Economy
	market  *pb.Market // The same.
	// technology is the same for what the nation knows and researches.
	technology *pb.Technology
	espionage  *pb.Espionage      // The same for its spies.
	embassies  []*pb.Embassy      // And for what its embassies show, by the key of the host.
	contracts  []*pb.Contract     // And for its subsidies and loans.
	sieges     []*pb.Siege        // And for the sieges that it has a part in.
	blockades  *pb.Blockades      // And for the blockades that it has a part in, or nil.
	standing   *pb.StandingOrders // And for its standing orders.
	// warfare is the same for wars, truces and causes, and was made from warStamp once warfareRead is set.
	warfare     *pb.Warfare
	warStamp    warStamp
	warfareRead bool
	occupations []*pb.Occupation // And for the occupations that it has a part in.
	// obligations is the same for pacts, notices and calls.
	obligations *pb.Obligations
	// relations is the same for how all nations stand, by key, and treaties for its treaties and proposals.
	relations []*pb.Relation
	treaties  *pb.Treaties
	// peace is the same for the points in its wars and the peace conferences that it may know of.
	peace *pb.PeaceTalks
	// minors is the same for the minor nations that it knows of, by key.
	minors []*pb.MinorNation
	// congress is the same for the Congress, with the claims in it that the nation has.
	congress *pb.Congress
	claims   []diplomacy.Claim
	// events is the same for the historical events that it may know of, or nil.
	events *pb.HistoricalEvents
	// reach is where its supply reaches, made from reachStamp. Use [Vision.reach].
	reach      *pb.SupplyReach
	reachStamp reachStamp

	// strikes are those of its own units in the last round that it may know of, and glimpses are the foreign units that it
	// saw before a round, which are empty between two updates.
	strikes  []military.Strike
	glimpses []glimpse

	// journal is what the nation may read later, and read the parts of its view that it was last written from.
	journal journal
	read    pages
	tallies []tally // Empty between two updates.
}

// New returns the vision of a world at tick 0, with everything around the first units and provinces
// already visible. The secret must be random and the same whenever the match is played again.
func New(w *world.World, params Params, secret Secret) *Vision {
	v := newVision(w, params, secret)
	v.Update(0)
	return v
}

// newVision returns vision in which nobody has seen anything.
func newVision(w *world.World, params Params, secret Secret) *Vision {
	v := &Vision{world: w, params: params, secret: secret, issuer: newIssuer(secret), names: newNames(w)}
	v.tiles, v.areas = areas(w, params)
	v.state.owners = make([]world.NationID, len(v.areas))
	v.state.occupiers = make([]world.NationID, len(v.areas))
	v.townHexes, v.townAt = make([]int32, len(v.areas)), make([]world.ProvinceID, hexCount)
	for i := range v.townHexes {
		v.townHexes[i] = -1
	}
	for town := range w.Towns() {
		v.townHexes[town.Province] = indexOf(town.Hex)
		v.townAt[indexOf(town.Hex)] = town.Province
	}
	provinceAt := make([]world.ProvinceID, hexCount)
	for i := range provinceAt {
		provinceAt[i] = w.Tile(hexAt(int32(i))).Province //nolint:gosec // Below 54,000.
	}
	for n := range w.Nations() {
		for int(n.ID) >= len(v.nations) {
			v.nations = append(v.nations, nil)
		}
		v.nations[n.ID] = &sight{
			minor:        w.IsMinor(n.ID),
			eyes:         make([]uint32, hexCount),
			sources:      make([]uint32, hexCount),
			lastSeen:     make([]uint32, hexCount),
			lastOwner:    make([]world.NationID, hexCount),
			lastOccupier: map[int32]world.NationID{},
			lastUnits:    map[int32][]seenUnit{},
			holders:      make([]holder, len(v.tiles)),
			provinceAt:   provinceAt,
		}
		for p := range w.Provinces() {
			v.nations[n.ID].outdate(p.ID)
		}
	}
	v.state.allies = make([]uint64, len(v.nations))
	return v
}

// areas returns the hexes of each province and those that its owner sees. Geography never changes, so
// this is done once.
func areas(w *world.World, params Params) (tiles, seen [][]int32) {
	tiles = [][]int32{nil} // There is no province 0.
	for range w.Provinces() {
		tiles = append(tiles, nil)
	}
	for i := range int32(hexCount) {
		province := w.Tile(hexAt(i)).Province
		tiles[province] = append(tiles[province], i)
	}

	seen = make([][]int32, len(tiles))
	addedTo := make([]world.ProvinceID, hexCount) // The last province whose area took each hex.
	var hexes []int32
	for p := range w.Provinces() {
		add := func(centre world.Hex, radius int) {
			hexes = appendDisc(hexes[:0], disc{centre, radius}, nil)
			for _, i := range hexes {
				if addedTo[i] != p.ID {
					addedTo[i] = p.ID
					seen[p.ID] = append(seen[p.ID], i)
				}
			}
		}
		if town, ok := w.Town(p.Town); ok {
			add(town.Hex, params.Town)
			for _, i := range tiles[p.ID] {
				add(hexAt(i), params.Province)
			}
		}
	}
	return tiles, seen
}

// Update brings vision up to date with the world after a tick. The loop runs it in the vision slot,
// at the base cadence, once everything else in the tick is done.
//
// The work depends on how much changed, not on how much is visible.
func (v *Vision) Update(tick kernel.Tick) {
	next := observe(v.world, v.params, v.spare)
	v.readMarches(next.units)
	v.readOrders(next.units)
	v.readSupply(next.units)
	v.advance(tick, next)
}

// observe returns the state of the world. It uses the memory of a state that is no longer needed.
func observe(w *world.World, params Params, spare state) state {
	s := state{
		units: spare.units[:0], owners: spare.owners[:0], occupiers: spare.occupiers[:0], watched: spare.watched[:0],
		allies: append(spare.allies[:0], 0), // There is no nation 0.
	}
	for u := range w.Units() {
		radius := 0 // A unit aboard sees nothing that its ship does not.
		if u.Carrier == 0 {
			radius = params.Unit(u)
		}
		s.units = append(s.units, source{
			Unit: u, index: indexOf(u.Hex), radius: radius, next: -1, previous: -1,
			order: world.Order{Unit: u.ID, Stance: world.DefensiveStance},
		})
	}
	s.owners, s.occupiers = append(s.owners, 0), append(s.occupiers, 0) // There is no province 0.
	s.owners, s.occupiers = w.Holders(s.owners, s.occupiers)
	if params.Watched != nil {
		s.watched = slices.AppendSeq(s.watched, params.Watched)
	}
	for n := range w.Nations() {
		allies := uint64(0)
		if params.Allies != nil {
			allies = params.Allies(n.ID)
		}
		s.allies = append(s.allies, allies)
	}
	return s
}

// advance moves vision on to a new state.
func (v *Vision) advance(tick kernel.Tick, next state) {
	newOwners := !slices.Equal(v.state.owners, next.owners) || !slices.Equal(v.state.occupiers, next.occupiers)
	if newOwners {
		v.ownersRevision++
	}
	strikes := v.takeFights(tick)
	v.look(tick, next)
	v.number()
	v.tellStrikes(strikes)
	v.dropFallen()
	v.updateEconomy(newOwners)
	v.updateMarket()
	v.updateEspionage()
	v.updateEmbassies()
	v.updateContracts()
	v.updateStanding()
	v.readSieges()
	v.readBlockades()
	v.readWarfare()
	v.readOccupations()
	v.readObligations()
	v.readMinors() // Before the relations.
	v.readRelations()
	v.readTreaties()
	v.readPeace()
	v.readVassals()
	v.readEliminations()
	v.readScoreboard() // After the eliminations.
	v.readCongress()
	v.readEvents()
	v.writeJournals()
}

// look works out what everybody sees in a new state. It first finds what each nation sees by its own eyes, and then
// what that and its allies and spies show it.
func (v *Vision) look(tick kernel.Tick, next state) {
	for _, s := range v.nations {
		if s != nil {
			s.log.trim()
		}
	}
	partings, unions := v.allianceChanges(next.allies)
	v.listEyes(partings, (*sight).listBefore)
	v.openEyes(next)
	v.listEyes(unions, (*sight).listAfter)
	v.share(next)
	for p, owner := range v.state.owners {
		if owner != next.owners[p] || v.state.occupiers[p] != next.occupiers[p] {
			v.outdate(world.ProvinceID(p)) //nolint:gosec // An index.
		}
		if owner != next.owners[p] {
			v.logOwner(v.tiles[p], owner)
		} else if occupier := v.state.occupiers[p]; occupier != next.occupiers[p] {
			v.logOwner([]int32{v.townHexes[p]}, owner) // It has a town, or nobody could occupy it.
		}
	}

	v.remember()
	v.spare, v.state, v.tick = v.state, next, tick
}

// openEyes works out what each nation sees by its own eyes in a new state, and lists what is new and what is gone. It first
// adds everything that sees from a new place and then removes the old places, so a hex that is seen before and after is
// in neither list. What a unit sees from both its old and its new place is left alone, which is most of it for a unit
// that goes one step.
func (v *Vision) openEyes(next state) {
	for _, s := range v.nations {
		if s != nil {
			s.lit, s.unlit = s.lit[:0], s.unlit[:0]
		}
	}
	v.gone = v.gone[:0]
	old := v.state.units
	v.settled, v.moved = len(old) == len(next.units), v.moved[:0]
	for i := range next.units {
		u := &next.units[i]
		for len(old) > 0 && old[0].ID < u.ID {
			v.gone = append(v.gone, departure{source: old[0]})
			old = old[1:]
		}
		if len(old) > 0 && old[0].ID == u.ID {
			if u.Carrier == 0 { // One that has gone aboard is gone from the map.
				old[0].next = u.index
			}
			u.previous = int32(len(v.state.units) - len(old)) //nolint:gosec // Far fewer than 2^31 fit in memory.
			if x := &old[0]; x.index != u.index || x.Owner != u.Owner || x.Carrier != u.Carrier {
				v.moved = append(v.moved, int32(i)) //nolint:gosec // Far fewer than 2^31 fit in memory.
			}
			if x := &old[0]; x.index == u.index && x.radius == u.radius && x.Owner == u.Owner {
				old = old[1:]
				continue
			}
			before := old[0]
			old = old[1:]
			if before.Owner == u.Owner {
				from := before.disc()
				v.gone = append(v.gone, departure{before, u.disc(), true})
				v.nations[u.Owner].open(v.around(u, &from))
				continue
			}
			v.gone = append(v.gone, departure{source: before})
		} else {
			v.settled = false
		}
		v.nations[u.Owner].open(v.around(u, nil))
	}
	for _, u := range old {
		v.gone = append(v.gone, departure{source: u})
	}
	for p, owner := range next.owners {
		if owner != 0 && owner != v.state.owners[p] {
			v.nations[owner].open(v.areas[p])
		}
	}

	for i := range v.gone {
		u := &v.gone[i]
		var now *disc
		if u.stays {
			now = &u.now
		}
		v.nations[u.Owner].close(v.around(&u.source, now))
	}
	for p, owner := range v.state.owners {
		if owner != 0 && owner != next.owners[p] {
			v.nations[owner].close(v.areas[p])
		}
	}
}

// lookAt calls see or unsee for the provinces that are in the first list and not in the second. A spy shows
// exactly the hexes of the province, and none around it.
func (v *Vision) lookAt(list, except []world.Watch, look func(*sight, []int32)) {
	for _, w := range list {
		if !slices.Contains(except, w) { // There are few.
			look(v.nations[w.Nation], v.tiles[w.Province])
		}
	}
}

// around returns the hexes that a unit sees, except those in another disc. The result is valid until
// the next call.
func (v *Vision) around(u *source, except *disc) []int32 {
	v.disc = appendDisc(v.disc[:0], u.disc(), except)
	return v.disc
}

// open adds something of the nation that sees some hexes.
func (s *sight) open(hexes []int32) {
	for _, i := range hexes {
		if s.eyes[i] == 0 {
			s.lit = append(s.lit, i)
		}
		s.eyes[i]++
	}
}

// close removes something of the nation that saw some hexes.
func (s *sight) close(hexes []int32) {
	for _, i := range hexes {
		s.eyes[i]--
		if s.eyes[i] == 0 {
			s.unlit = append(s.unlit, i)
		}
	}
}

// see adds something that shows the nation some hexes, each once.
func (s *sight) see(hexes []int32) {
	for _, i := range hexes {
		if s.sources[i] == 0 {
			s.shifted = true
			s.outdate(s.provinceAt[i])
			if s.lastSeen[i] != 0 {
				s.log.add(i, hexState{s.lastSeen[i] - 1 + markExplored, s.lastOwner[i], s.lastOccupier[i]})
				s.lastSeen[i], s.lastOwner[i] = 0, 0
				delete(s.lastOccupier, i)
				delete(s.lastUnits, i)
			} else {
				s.log.add(i, hexState{mark: markUnexplored})
				s.known++
			}
		}
		s.sources[i]++
	}
}

// unsee removes something that showed it some hexes.
func (s *sight) unsee(hexes []int32) {
	for _, i := range hexes {
		s.sources[i]--
		if s.sources[i] == 0 {
			s.shifted = true
			s.dark = append(s.dark, i)
		}
	}
}

func (s *sight) level(i int32) Level {
	switch {
	case s.sources[i] > 0:
		return Visible
	case s.lastSeen[i] > 0:
		return Explored
	}
	return Unexplored
}

// sightOf returns the sight of a nation, or nil if there is no such nation.
func (v *Vision) sightOf(id world.NationID) *sight {
	if int64(id) >= int64(len(v.nations)) {
		return nil
	}
	return v.nations[id]
}

// Level returns how well a nation knows a hex. A nation that does not exist knows nothing.
func (v *Vision) Level(nation world.NationID, h world.Hex) Level {
	s := v.sightOf(nation)
	if s == nil {
		return Unexplored
	}
	return s.level(indexOf(h))
}
