package planner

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
// they flee to a harbour without enemies. It neither builds ships nor lands anybody: a plan for that belongs here.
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
	for _, u := range f.ships.free() {
		foes := f.foeShips.near(u.at, coastWatch)
		danger := len(foes) > 0 && f.rules.odds(foes, f.ships.near(u.at, atTown), even) >= fleeOdds
		best, least := place(-1), 0
		for _, h := range harbours {
			if away := u.at.distance(h); len(f.foeShips.near(h, coastWatch)) == 0 && (best < 0 || away < least) {
				best, least = h, away
			}
		}
		if best >= 0 && least > atTown && (danger || u.short || u.order == 0) {
			f.send(force{u}, best, false)
		}
	}
}
