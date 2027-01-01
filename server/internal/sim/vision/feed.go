package vision

import (
	"cmp"
	"math/bits"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// logSize is how many changes a log holds before it drops the older half. A few hundred per tick are
// many, and a client that is so far behind gets a snapshot.
const logSize = 1 << 14

// changeLog lists the hexes of which a nation learned something, oldest first, with what it knew before.
// It is what deltas are made from. It is not part of the match state, so nothing in the match may
// depend on it.
type changeLog struct {
	entries []change
	dropped uint64 // How many entries were there before the first one that is left.
}

type change struct {
	index  int32
	before hexState
}

func (l *changeLog) add(i int32, before hexState) {
	l.entries = append(l.entries, change{i, before})
}

// trim makes room. It runs before an update adds something, so a feed that was up to date never loses
// what it needs.
func (l *changeLog) trim() {
	if len(l.entries) > logSize {
		half := len(l.entries) / 2
		l.entries = append(l.entries[:0], l.entries[half:]...)
		l.dropped += uint64(half) //nolint:gosec // Positive.
	}
}

func (l *changeLog) end() uint64 { return l.dropped + uint64(len(l.entries)) }

// logOwner notes that hexes had another owner or occupier, for the nations that see them before and after. Those
// that see them only now have an older entry, which is the one that counts. Those that see them no
// longer remember the old owner.
func (v *Vision) logOwner(hexes []int32, before world.NationID) {
	for _, s := range v.nations {
		if s == nil {
			continue
		}
		for _, i := range hexes {
			if s.sources[i] > 0 {
				s.log.add(i, hexState{markVisible, before, v.state.occupiers[v.townAt[i]]})
			}
		}
	}
}

// differ is scratch space for finding out what changed.
type differ struct {
	changed [(hexCount + 63) / 64]uint64 // A bit for each hex, all 0 between uses.
	before  [hexCount]hexState           // Valid only where the bit is 1.
}

// Feed is what one connection of a player has been sent. Each connection needs its own, because each
// has its own last view. A new connection starts with a new Feed.
//
// It is not part of the match state and is lost in a restart. Use it only where [Vision.Update] is
// called too, never at the same time.
type Feed struct {
	vision *Vision
	nation world.NationID
	sight  *sight

	sequence uint32      // Of the last message.
	based    bool        // Whether the client has a view.
	tick     kernel.Tick // Of the last message.
	position uint64      // Up to where in the log the client is.
	units    []visibleUnit
	economy  *pb.Economy
	market   *pb.Market
	// technology is that of the last message, like economy.
	technology *pb.Technology
	espionage  *pb.Espionage      // The same.
	embassies  []*pb.Embassy      // And this.
	contracts  []*pb.Contract     // And this.
	sieges     []*pb.Siege        // And this.
	blockades  *pb.Blockades      // And this.
	standing   *pb.StandingOrders // And this.
	warfare    *pb.Warfare        // And this.
	// occupations is that of the last message, like economy.
	occupations []*pb.Occupation
	reach       *pb.SupplyReach   // The same.
	obligations *pb.Obligations   // The same.
	relations   []*pb.Relation    // The same.
	treaties    *pb.Treaties      // The same.
	peace       *pb.PeaceTalks    // The same.
	minors      []*pb.MinorNation // The same.
	vassalages  *pb.Vassalages    // The same.
	congress    *pb.Congress      // The same.
	scoreboard  *pb.Scoreboard    // The same.
	events      *pb.HistoricalEvents
	eliminated  int           // How many nations the client knows to have lost.
	spare       []visibleUnit // Only its memory is used again.
	// shown has the messages of units, in the same order, and list those in the order of a view. Only [Feed.Catch] uses them.
	shown []shownUnit
	list  []*pb.Unit
}

// Feed returns the start of a feed for a nation, and whether there is such a nation. Take the nation
// from the session.
func (v *Vision) Feed(nation world.NationID) (*Feed, bool) {
	s := v.sightOf(nation)
	if s == nil {
		return nil, false
	}
	return &Feed{vision: v, nation: nation, sight: s}, true
}

// Reset forgets what the client has, so that the next message is a snapshot. Call it whenever a message
// from Next was not sent, because the client cannot use the one after it.
func (f *Feed) Reset() { f.based = false }

// Next returns the message that brings the client up to date with the last update of vision: a
// ViewDelta, or a ViewSnapshot if it has no view, is too far behind or if that is smaller. The caller
// owns the result, except for its economy, market, technology, espionage and embassies as in [Vision.Snapshot], and
// must send it, or else call [Feed.Reset].
//
// Send one at a fixed pace even if it says that nothing changed. Whether there is a message, and of
// which kind and size, then depends only on what the player may know.
func (f *Feed) Next() *pb.ServerMessage {
	f.sequence++
	f.units, f.spare = f.vision.appendVisible(f.spare[:0], f.sight, f.nation), f.units
	var delta *pb.ViewDelta
	if f.based && f.position >= f.sight.log.dropped {
		delta = f.delta(f.spare, f.units)
	}
	f.based, f.position, f.tick = true, f.sight.log.end(), f.vision.tick
	f.economy, f.market = f.sight.economy, f.sight.market
	f.technology, f.espionage = f.sight.technology, f.sight.espionage
	f.embassies, f.sieges = f.sight.embassies, f.sight.sieges
	f.contracts, f.standing = f.sight.contracts, f.sight.standing
	f.warfare, f.occupations = f.sight.warfare, f.sight.occupations
	f.reach, f.obligations = f.vision.reach(f.nation, f.sight), f.sight.obligations
	f.relations, f.treaties = f.sight.relations, f.sight.treaties
	f.peace, f.minors = f.sight.peace, f.sight.minors
	f.vassalages, f.eliminated = f.vision.vassalages, len(f.vision.eliminated)
	f.congress, f.blockades = f.sight.congress, f.sight.blockades
	f.scoreboard, f.events = f.vision.scoreboard, f.sight.events

	if delta == nil || !f.surelySmaller(delta) {
		snapshot, _ := f.vision.Snapshot(f.nation) // The nation exists.
		snapshot.Sequence = f.sequence
		if delta == nil || proto.Size(delta) > proto.Size(snapshot) {
			return &pb.ServerMessage{Message: &pb.ServerMessage_ViewSnapshot{ViewSnapshot: snapshot}}
		}
	}
	return &pb.ServerMessage{Message: &pb.ServerMessage_ViewDelta{ViewDelta: delta}}
}

// surelySmaller reports whether a delta is smaller than a snapshot without building one, which is slow.
// Everything in the delta about units and parts of the economy, market, technology and espionage that are there is in a
// snapshot too, in as many bytes or more. Besides that, a snapshot has at least one byte for each known hex.
func (f *Feed) surelySmaller(delta *pb.ViewDelta) bool {
	return f.sight.known >= proto.Size(&pb.ViewDelta{
		NewHexes: delta.NewHexes, NewTowns: delta.NewTowns,
		ChangedHexes: delta.ChangedHexes, RemovedUnits: delta.RemovedUnits,
		Strikes: delta.Strikes, LostUnits: delta.LostUnits,
		Economy: onlyGone(delta.Economy), Market: onlyGoneMarket(delta.Market), Technology: onlyWrapped(delta.Technology),
		Espionage: onlyGoneSpies(delta.Espionage), Embassies: onlyGoneEmbassies(delta.Embassies),
		Contracts:   onlyGoneContracts(delta.Contracts),
		Sieges:      onlyGoneSieges(delta.Sieges),
		Occupations: onlyGoneOccupations(delta.Occupations),
	})
}

func (f *Feed) delta(before, now []visibleUnit) *pb.ViewDelta {
	delta := &pb.ViewDelta{
		Sequence: f.sequence,
		Tick:     uint32(f.vision.tick), //nolint:gosec // 32 bits last 27 years.
	}
	f.addHexes(delta)
	f.addUnits(delta, before, now)
	f.addFights(delta, before, now)
	delta.Economy = economyDelta(f.economy, f.sight.economy)
	delta.Market = marketDelta(f.market, f.sight.market)
	delta.Technology = technologyDelta(f.technology, f.sight.technology)
	delta.Espionage = espionageDelta(f.espionage, f.sight.espionage)
	delta.Embassies = embassyDelta(f.embassies, f.sight.embassies)
	delta.Contracts = contractDelta(f.contracts, f.sight.contracts)
	delta.Sieges = siegeDelta(f.sieges, f.sight.sieges)
	delta.StandingOrders = standingDelta(f.standing, f.sight.standing)
	delta.Warfare = warfareDelta(f.warfare, f.sight.warfare)
	delta.Occupations = occupationDelta(f.occupations, f.sight.occupations)
	if now := f.vision.reach(f.nation, f.sight); now != f.reach {
		delta.SupplyReach = now
	}
	delta.Obligations = obligationsDelta(f.obligations, f.sight.obligations)
	delta.Relations = relationsDelta(f.relations, f.sight.relations)
	delta.Treaties = treatiesDelta(f.treaties, f.sight.treaties)
	delta.PeaceTalks = peaceDelta(f.peace, f.sight.peace)
	delta.MinorNations = minorsDelta(f.minors, f.sight.minors)
	delta.Vassalages = vassalDelta(f.vassalages, f.vision.vassalages)
	if f.sight.congress != f.congress { // It is never gone again.
		delta.Congress = f.sight.congress
	}
	if f.vision.scoreboard != f.scoreboard { // It is never gone again.
		delta.Scoreboard = f.vision.scoreboard
	}
	if f.sight.events != f.events { // They are never gone again.
		delta.HistoricalEvents = f.sight.events
	}
	delta.Blockades = blockadesDelta(f.blockades, f.sight.blockades)
	delta.Eliminated = f.vision.eliminated[f.eliminated:]
	return delta
}

func (f *Feed) addHexes(delta *pb.ViewDelta) {
	v, s, diff := f.vision, f.sight, &f.vision.diff
	for _, c := range s.log.entries[f.position-s.log.dropped:] {
		word, bit := &diff.changed[c.index/64], uint64(1)<<(c.index%64)
		if *word&bit == 0 { // Only the oldest entry says what the client has.
			*word |= bit
			diff.before[c.index] = c.before
		}
	}

	var fresh []int32
	var groups []group
	for w := range diff.changed {
		for ; diff.changed[w] != 0; diff.changed[w] &= diff.changed[w] - 1 {
			i := int32(w*64 + bits.TrailingZeros64(diff.changed[w])) //nolint:gosec // Below 54,000.
			before, now := diff.before[i], v.known(s, i)
			switch {
			case before == now:
				continue
			case before.mark == markUnexplored:
				fresh = append(fresh, i)
			default:
				groups = addToGroup(groups, i, before, now)
			}
			delta.LastSeenUnits = v.appendLastSeen(delta.LastSeenUnits, s, i)
		}
	}
	for _, g := range groups {
		c := &pb.HexChange{Stretches: g.stretches, Visible: g.visible(), LastSeenTick: g.lastSeenTick()}
		if g.newOwner {
			c.Owner = proto.String(v.nationKey(g.owner))
		}
		if g.newOccupier {
			c.Occupier = proto.String(v.nationKey(g.occupier))
		}
		delta.ChangedHexes = append(delta.ChangedHexes, c)
	}
	if len(fresh) > 0 {
		delta.NewHexes = v.viewHexes(s, fresh)
		delta.NewTowns = v.viewTowns(func(i int32) bool {
			_, ok := slices.BinarySearch(fresh, i)
			return ok
		})
	}
}

// group is a set of hexes that change in the same way.
type group struct {
	hexState              // The owner and the occupier are 0 if they are not new.
	newOwner, newOccupier bool
	// stretches is as in the message, and end is where the last stretch ends.
	stretches []uint32
	end       int32
}

// addToGroup adds a hex to the group that it belongs to. Hexes must come in ascending order. There are
// few groups: one for those that become visible, one for each tick at which others were last visible,
// and more only when a province changes hands.
func addToGroup(groups []group, i int32, before, now hexState) []group {
	newOwner, newOccupier := before.owner != now.owner, before.occupier != now.occupier
	if !newOwner {
		now.owner = 0
	}
	if !newOccupier {
		now.occupier = 0
	}
	at := slices.IndexFunc(groups, func(g group) bool {
		return g.hexState == now && g.newOwner == newOwner && g.newOccupier == newOccupier
	})
	if at < 0 {
		at = len(groups)
		groups = append(groups, group{hexState: now, newOwner: newOwner, newOccupier: newOccupier})
	}
	g := &groups[at]
	if len(g.stretches) > 0 && g.end == i {
		g.stretches[len(g.stretches)-1]++
	} else {
		g.stretches = append(g.stretches, uint32(i-g.end), 1) //nolint:gosec // Never negative.
	}
	g.end = i + 1
	return groups
}

// addUnits compares two lists of units that are both in the order of their server IDs.
func (f *Feed) addUnits(delta *pb.ViewDelta, before, now []visibleUnit) {
	id := func(u visibleUnit) uint64 { return f.vision.issuer.id(f.nation, u.serial) }
	var fresh []visibleUnit
	for _, u := range now {
		for len(before) > 0 && before[0].unit < u.unit {
			delta.RemovedUnits = append(delta.RemovedUnits, id(before[0]))
			before = before[1:]
		}
		if len(before) == 0 || before[0].unit != u.unit {
			fresh = append(fresh, u)
			continue
		}
		old := before[0]
		before = before[1:]
		switch {
		case old.serial != u.serial: // It went away and came back, so it is another unit to the player.
			delta.RemovedUnits = append(delta.RemovedUnits, id(old))
			fresh = append(fresh, u)
		case old.seenUnit != u.seenUnit:
			fresh = append(fresh, u)
		case old.index != u.index || old.leg != u.leg || !slices.Equal(old.route, u.route) ||
			old.task.stance != u.task.stance || old.task.routed != u.task.routed || !old.task.equal(&u.task) || old.force != u.force ||
			old.aboard != u.aboard:
			move := unitMove(id(u), old, u)
			f.vision.changeTask(move, f.nation, &old.task, &u.task)
			changeForce(move, old.force, u.force)
			if u.aboard != old.aboard {
				move.Aboard = proto.Uint64(0)
				if u.aboard != 0 {
					move.Aboard = proto.Uint64(f.vision.issuer.id(f.nation, u.aboard))
				}
			}
			delta.MovedUnits = append(delta.MovedUnits, move)
		}
	}
	for _, u := range before {
		delta.RemovedUnits = append(delta.RemovedUnits, id(u))
	}
	delta.Units = f.vision.viewUnits(f.nation, fresh)
	// The order of server IDs would tell which unit is older.
	slices.Sort(delta.RemovedUnits)
	slices.SortFunc(delta.MovedUnits, func(a, b *pb.UnitMove) int { return cmp.Compare(a.GetId(), b.GetId()) })
}
