package vision

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file tells a nation whom its own units struck, and how those went that are gone. See "What a fight shows" in
// docs/design/anti-cheat.md. Nobody is told of the strikes or the end of a unit of another nation.
//
// Both are things that happened, so only deltas have them, and a snapshot does not. None of it is state: a match that is
// restored has no clients yet, and the first message to each of them is a snapshot.

const (
	// endedTicks is for how long it is known how a unit went, for clients that are behind. They are dropped far sooner.
	endedTicks = 300
	// hideRange is how far from the place where a nation saw a foreign unit before a round its own units can be after it
	// and have struck it: both may have gone one hex in between, and the two are next to each other then. The unit
	// that strikes stays where it is for the rest of the tick.
	hideRange = 2
)

// glimpse is a foreign unit that a nation saw at the last update.
type glimpse struct {
	unit world.UnitID
	at   world.Hex
}

// ending is a unit that is gone, and when it went.
type ending struct {
	military.Ended
	tick kernel.Tick
}

// takeFights takes what has happened since the last update, before this one changes what the nations see. It returns who
// struck whom, and notes which foreign units each nation with a strike saw until now.
func (v *Vision) takeFights(tick kernel.Tick) []military.Strike {
	if v.books.News == nil {
		return nil
	}
	v.ended = slices.DeleteFunc(v.ended, func(e ending) bool { return tick-e.tick >= endedTicks })
	for _, e := range v.books.News.Ended() {
		v.ended = append(v.ended, ending{e, tick})
	}
	strikes := v.books.News.Strikes()
	for _, x := range strikes {
		at, ok := findSource(v.state.units, x.Unit)
		if !ok {
			continue
		}
		owner := v.state.units[at].Owner
		if s := v.nations[owner]; !s.minor && len(s.glimpses) == 0 {
			for i, serial := range s.serials {
				if u := &v.state.units[i]; serial != 0 && u.Owner != owner {
					s.glimpses = append(s.glimpses, glimpse{u.ID, u.Hex})
				}
			}
		}
	}
	return strikes
}

// tellStrikes decides which strikes of a round each nation may know of, once it is clear what it sees after it.
//
// Nothing is told about a target that is out of view now. But that alone would tell how it went. A unit strikes whoever is
// in reach, so if an enemy is still there and no strike is told, the one that is gone took it and fell. Had it gone
// aboard a ship, the other one would have been struck. So near a foreign unit that is gone no strike is told at all, and
// whether that happens follows from nothing but what the nation sees.
func (v *Vision) tellStrikes(strikes []military.Strike) {
	if v.tick%military.RoundTicks != 0 {
		return
	}
	v.struckAt = v.tick
	for id, s := range v.nations {
		if s != nil {
			s.strikes = s.strikes[:0]
			s.glimpses = slices.DeleteFunc(s.glimpses, func(g glimpse) bool {
				at, ok := findSource(v.state.units, g.unit)
				return ok && s.shows(&v.state.units[at], id)
			})
		}
	}
	for _, x := range strikes {
		at, ok := findSource(v.state.units, x.Unit)
		if !ok {
			continue
		}
		u := &v.state.units[at]
		s := v.nations[u.Owner]
		if s.minor || u.previous < 0 || v.spare.units[u.previous].Owner != u.Owner {
			continue
		}
		if !slices.ContainsFunc(s.glimpses, func(g glimpse) bool { return g.at.Distance(u.Hex) <= hideRange }) {
			s.strikes = append(s.strikes, x)
		}
	}
	for _, s := range v.nations {
		if s != nil {
			s.glimpses = s.glimpses[:0]
		}
	}
}

func findSource(units []source, id world.UnitID) (int, bool) {
	return slices.BinarySearchFunc(units, id, func(u source, id world.UnitID) int { return cmp.Compare(u.ID, id) })
}

// disbandedNow reports whether the nation of a unit sent it home in this update.
func (v *Vision) disbandedNow(id world.UnitID) bool {
	return slices.ContainsFunc(v.ended, func(e ending) bool {
		return e.tick == v.tick && e.Unit == id && e.Why == military.Disbanded
	})
}

// addFights adds what has happened since the last message to the units of the nation itself. Both lists are in the order of
// the server IDs of the units. Whatever is not in them has no ID in this view, so nothing can be said about it.
func (f *Feed) addFights(delta *pb.ViewDelta, before, now []visibleUnit) {
	v := f.vision
	find := func(units []visibleUnit, id world.UnitID) (viewID uint64, own, ok bool) {
		at, ok := slices.BinarySearchFunc(units, id, func(u visibleUnit, id world.UnitID) int { return cmp.Compare(u.unit, id) })
		if !ok {
			return 0, false, false
		}
		return v.issuer.id(f.nation, units[at].serial), units[at].owner == f.nation, true
	}
	if v.struckAt > f.tick {
		for _, x := range f.sight.strikes {
			unit, own, ok := find(now, x.Unit)
			target, _, seen := find(now, x.Target)
			if ok && own && seen {
				delta.Strikes = append(delta.Strikes, &pb.Strike{Unit: unit, Target: target})
			}
		}
	}
	for _, e := range v.ended {
		if e.tick <= f.tick {
			continue
		}
		if unit, own, ok := find(before, e.Unit); ok && own {
			delta.LostUnits = append(delta.LostUnits, &pb.LostUnit{Unit: unit, Reason: pb.UnitEnd(e.Why)}) // The numbers are the same.
		}
	}
	// The order of server IDs would tell which unit is older.
	slices.SortFunc(delta.Strikes, func(a, b *pb.Strike) int { return cmp.Compare(a.GetUnit(), b.GetUnit()) })
	slices.SortFunc(delta.LostUnits, func(a, b *pb.LostUnit) int { return cmp.Compare(a.GetUnit(), b.GetUnit()) })
}
