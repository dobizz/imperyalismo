package planner

import "slices"

const (
	// coastWatch is how near to a harbour of the nation hostile warships are a matter for its own, and coastGuard how far
	// away those may be that come.
	coastWatch, coastGuard = 6, 30
	// seaOdds are those with which ships attack, and fleeOdds those of the enemy from which they flee.
	seaOdds, fleeOdds = 130, 110
)

// harbours returns the water at the towns of the nation from which ships can sail.
func (f *front) harbours() (list []place) {
	coastal := map[string]bool{}
	for _, p := range f.view.GetEconomy().GetProvinces() {
		coastal[p.GetProvince()] = p.GetHarbour()
	}
	for _, t := range f.towns {
		if t.holder != f.nation || !coastal[t.province] {
			continue
		}
		if p, ok := f.water(t.at); ok {
			list = append(list, p)
		}
	}
	return list
}

// water returns the sea nearest to a place, within a few hexes.
func (f *front) water(at place) (place, bool) {
	ring, seen := []place{at}, map[place]bool{at: true}
	for range coastWatch {
		var next []place
		for _, p := range ring {
			for _, x := range p.around() {
				if f.memory.atlas.sea(x) {
					return x, true
				}
				if !seen[x] {
					seen[x] = true
					next = append(next, x)
				}
			}
		}
		ring = next
	}
	return 0, false
}

// sail lets the warships that the nation has drive off those that come near its harbours, if they beat them. Else
// they flee to a harbour without enemies. With nothing to do at home they blockade an enemy. It neither builds ships nor
// lands anybody: a plan for that belongs here.
func (f *front) sail() {
	if len(f.ships) == 0 {
		return
	}
	harbours := f.harbours()
	even := ground{cover: 100}
	for _, h := range harbours {
		foes := f.foeShips.near(h, coastWatch)
		if len(foes) == 0 {
			continue
		}
		near := f.ships.free().near(h, coastGuard)
		if f.rules.odds(near, foes, even) >= seaOdds {
			near.take()
			f.send(near, foes[0].at, true)
		}
	}
	if !f.mandate.keep {
		f.blockade(harbours)
	}
	for _, u := range f.ships.free() {
		foes := f.foeShips.near(u.at, coastWatch)
		danger := len(foes) > 0 && f.rules.odds(foes, f.ships.near(u.at, atTown), even) >= fleeOdds
		best, least := place(-1), 0
		for _, h := range harbours {
			if away := u.at.distance(h); len(f.foeShips.near(h, coastWatch)) == 0 && (best < 0 || away < least) {
				best, least = h, away
			}
		}
		if best >= 0 && least > atTown && (danger || u.short || u.order == 0 && !f.mandate.keep) {
			f.send(force{u}, best, false)
		}
	}
}

// blockade sends the warships that are ready to the nearest harbour of an enemy, if none is near those of the nation and
// they beat all that are known to be there. They take the cargo of the enemy on their way, and whatever stays at the
// harbour long enough closes it. Whether there is a port nobody knows.
func (f *front) blockade(harbours []place) {
	ready := slices.DeleteFunc(f.ships.free(), func(t *troop) bool { return !t.fit })
	for _, h := range harbours {
		if len(f.foeShips.near(h, coastWatch)) > 0 {
			return
		}
	}
	if len(ready) == 0 {
		return
	}
	lead := ready[0]
	best, least := place(-1), coastGuard+1
	for _, t := range f.towns {
		away := lead.at.distance(t.at)
		if away >= least || t.owner != t.holder || !f.hostile(t) {
			continue
		}
		at, ok := f.water(t.at)
		if ok && f.rules.odds(ready.near(at, coastGuard), f.foeShips.near(at, coastWatch), ground{cover: 100}) >= seaOdds {
			best, least = at, away
		}
	}
	if best >= 0 {
		fleet := ready.near(best, coastGuard)
		fleet.take()
		f.send(fleet, best, true)
	}
}
