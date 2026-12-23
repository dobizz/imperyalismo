package world

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// DepositStream is the name of the random stream for [World.PlaceDeposits]. Changing it changes every
// match.
const DepositStream = "world/deposits"

// startReachKey is the balance number of hexes around a capital that count as within its reach.
const startReachKey = "start_reach_hexes"

// ErrDepositsPlaced reports a second call of PlaceDeposits.
var ErrDepositsPlaced = errors.New("deposits are already placed")

// PlaceDeposits puts the deposits of the match on the map. Call it once, right after [New], with the
// stream of the match seed called [DepositStream]. The same world and stream give the same deposits.
//
// It works in this order:
//
//  1. Each nation that cannot extract a staple within its reach gets a deposit of it.
//  2. Each nation gets one deposit of a speciality on its own land, or else on free land in its reach.
//  3. Each region is filled up to its minimum.
//  4. The rest of each good, up to its number in the balance content, goes to regions by weight.
//
// Within a region every free hex where the good can be extracted is equally likely. A hex holds at most
// one deposit. No good appears outside its regions, except staples, and no region gets more than its
// maximum.
//
// It returns an [*Error] if the content leaves no room for a minimum or a start guarantee. On any
// error the world has no deposits.
func (w *World) PlaceDeposits(random *kernel.Stream) error {
	if w.deposits.last != 0 {
		return ErrDepositsPlaced
	}
	p := newPlacer(w, random)
	p.placeStarts()
	p.placeMinimums()
	p.placeRest()
	if p.failed != nil {
		return fmt.Errorf("place deposits: %w", p.failed)
	}
	slices.SortFunc(p.placed, func(a, b Deposit) int { return cmp.Compare(a.Hex.index(), b.Hex.index()) })
	for i := range p.placed {
		p.placed[i].ID = DepositID(i + 1) //nolint:gosec // At most one per hex.
	}
	w.deposits = newTable(p.placed)
	w.checkStarts(&p.problems)
	if p.problems.Total > 0 {
		w.deposits = table[DepositID, Deposit]{}
		return &p.problems
	}
	return nil
}

// CheckStarts checks that each nation in the match has the staples and at least one speciality within
// its reach. It returns an [*Error] with every problem.
func (w *World) CheckStarts() error {
	problems := &Error{}
	w.checkStarts(problems)
	if problems.Total > 0 {
		return problems
	}
	return nil
}

func (w *World) checkStarts(problems *Error) {
	goods := startGoods(w.content)
	if len(goods.staples)+len(goods.specialities) == 0 {
		return
	}
	at := map[Hex]string{} // For lookup only.
	for d := range w.Deposits() {
		at[d.Hex] = d.Good
	}
	land := w.landByProvince()
	for n := range w.Nations() {
		own, free := w.reach(n, land)
		near := slices.Concat(own, free)
		for _, staple := range goods.staples {
			if !w.grows(staple, near) && !slices.ContainsFunc(near, func(h Hex) bool { return at[h] == staple.Key }) {
				problems.report("nation %q has no %s within reach", n.Key, staple.Key)
			}
		}
		if len(goods.specialities) > 0 && !slices.ContainsFunc(near, func(h Hex) bool { return goods.specialities[at[h]] }) {
			problems.report("nation %q has no speciality within reach", n.Key)
		}
	}
}

type startList struct {
	staples      []content.Good
	specialities map[string]bool // For lookup only.
}

func startGoods(set *content.Set) startList {
	list := startList{specialities: map[string]bool{}}
	for key, good := range set.Goods.All() {
		switch good.Start {
		case content.StartStaple:
			list.staples = append(list.staples, good)
		case content.StartSpeciality:
			list.specialities[key] = true
		}
	}
	return list
}

// landByProvince returns the hexes of each province in map order, at the position of the province's ID.
func (w *World) landByProvince() [][]Hex {
	land := make([][]Hex, len(w.provinces.rows)+1)
	for i, tile := range w.tiles {
		land[tile.Province] = append(land[tile.Province], hexAtIndex(i))
	}
	return land
}

// reach returns the land that a nation can use at the start: its own, wherever that is, and land
// without an owner near the town of its capital.
func (w *World) reach(n Nation, land [][]Hex) (own, free []Hex) {
	for _, p := range w.provinces.rows {
		if p.Owner == n.ID {
			own = append(own, land[p.ID]...)
		}
	}
	radius, _ := w.content.Balance.Get(startReachKey)
	capital, _ := w.Province(n.Capital)
	town, _ := w.Town(capital.Town)
	for _, h := range town.Hex.Range(int(min(max(radius.Value, 0), Width))) {
		if province := w.provinces.rows[w.Tile(h).Province-1]; !province.Sea && province.Owner == 0 {
			free = append(free, h)
		}
	}
	return own, free
}

// grows reports whether the staple can be extracted somewhere on the land without a deposit. One food
// replaces another.
func (w *World) grows(staple content.Good, land []Hex) bool {
	for key, good := range w.content.Goods.All() {
		if key != staple.Key && (staple.Tier != content.TierFood || good.Tier != content.TierFood || good.Deposit != "") {
			continue
		}
		if slices.ContainsFunc(land, w.siteOf(key)) {
			return true
		}
	}
	return false
}

// siteOf returns whether a building that extracts the good can stand on a land hex.
func (w *World) siteOf(good string) func(Hex) bool {
	type site struct {
		terrain [TerrainCount]bool
		coast   bool
	}
	var sites []site
	for _, b := range w.content.Buildings.All() {
		if !slices.ContainsFunc(b.Extracts, func(e content.Extraction) bool { return string(e.Good) == good }) {
			continue
		}
		s := site{coast: b.Coast}
		for t := range s.terrain {
			s.terrain[t] = b.Terrain == ""
		}
		for i := range len(b.Terrain) {
			s.terrain[ParseTerrain(b.Terrain[i])] = true
		}
		sites = append(sites, s)
	}
	return func(h Hex) bool {
		for _, s := range sites {
			if s.terrain[w.Tile(h).Terrain] && (!s.coast ||
				slices.ContainsFunc(h.Neighbours(), func(n Hex) bool { return w.Tile(n).Terrain.IsSea() })) {
				return true
			}
		}
		return false
	}
}

// placer is the work of one call of PlaceDeposits.
type placer struct {
	world    *World
	random   *kernel.Stream
	failed   error // The first failed draw. Nothing is placed after it.
	problems Error
	land     [][]Hex         // From landByProvince.
	regions  []depositRegion // In key order.
	used     [Width * Height]bool
	placed   []Deposit
}

type depositRegion struct {
	content.DepositRegion
	hidden bool
	hexes  []Hex // Where the good can be extracted.
	count  int64
}

func newPlacer(w *World, random *kernel.Stream) *placer {
	p := &placer{world: w, random: random, land: w.landByProvince()}
	ids := make(map[string]ProvinceID, len(w.provinces.rows)) // For lookup only.
	for _, province := range w.provinces.rows {
		ids[province.Key] = province.ID
	}
	for _, r := range w.content.Deposits.All() {
		if r.Weight == 0 {
			continue
		}
		good, _ := w.content.Goods.Get(string(r.Good))
		region := depositRegion{DepositRegion: r, hidden: good.Deposit == content.DepositHidden}
		fits := w.siteOf(good.Key)
		for _, ref := range r.Provinces {
			for _, h := range p.land[ids[string(ref)]] {
				if fits(h) {
					region.hexes = append(region.hexes, h)
				}
			}
		}
		p.regions = append(p.regions, region)
	}
	return p
}

// draw returns a number from 0 to n-1, or 0 if this or an earlier draw failed.
func (p *placer) draw(n int64) int64 {
	if p.failed != nil {
		return 0
	}
	drawn, err := p.random.Int64N(n)
	p.failed = err
	return drawn
}

func (p *placer) unused(hexes []Hex) []Hex {
	var list []Hex
	for _, h := range hexes {
		if !p.used[h.index()] {
			list = append(list, h)
		}
	}
	return list
}

// place puts a deposit on one of the hexes, which must be unused and not empty.
func (p *placer) place(good string, hidden bool, hexes []Hex) {
	h := hexes[p.draw(int64(len(hexes)))]
	p.used[h.index()] = true
	p.placed = append(p.placed, Deposit{Good: good, Hex: h, Hidden: hidden})
}

// placeByWeight adds a deposit to one of the regions that are accepted and not full, on a hex among
// those that within returns for the region. It returns false if there is no such region.
func (p *placer) placeByWeight(accept func(*depositRegion) bool, within func([]Hex) []Hex) bool {
	type choice struct {
		region *depositRegion
		hexes  []Hex
	}
	var choices []choice
	var total int64
	for i := range p.regions {
		r := &p.regions[i]
		if r.count >= r.Max || !accept(r) {
			continue
		}
		if hexes := p.unused(within(r.hexes)); len(hexes) > 0 {
			choices = append(choices, choice{r, hexes})
			total += r.Weight
		}
	}
	if len(choices) == 0 {
		return false
	}
	ticket := p.draw(total)
	i := 0
	for ; ticket >= choices[i].region.Weight; i++ {
		ticket -= choices[i].region.Weight
	}
	chosen := choices[i]
	chosen.region.count++
	p.place(string(chosen.region.Good), chosen.region.hidden, chosen.hexes)
	return true
}

// placeStarts leaves a nation without its guarantee if there is no room. checkStarts reports that.
func (p *placer) placeStarts() {
	goods := startGoods(p.world.content)
	if len(goods.staples)+len(goods.specialities) == 0 {
		return
	}
	isSpeciality := func(r *depositRegion) bool { return goods.specialities[string(r.Good)] }
	for n := range p.world.Nations() {
		own, free := p.world.reach(n, p.land)
		near := slices.Concat(own, free)
		for _, staple := range goods.staples {
			if p.world.grows(staple, near) {
				continue
			}
			for _, hexes := range [][]Hex{p.unused(own), p.unused(free)} {
				if len(hexes) > 0 {
					p.place(staple.Key, false, hexes)
					break
				}
			}
		}
		for _, land := range [][]Hex{own, free} {
			var inside [Width * Height]bool
			for _, h := range land {
				inside[h.index()] = true
			}
			within := func(hexes []Hex) []Hex {
				return slices.DeleteFunc(slices.Clone(hexes), func(h Hex) bool { return !inside[h.index()] })
			}
			if p.placeByWeight(isSpeciality, within) {
				break
			}
		}
	}
}

func (p *placer) placeMinimums() {
	for i := range p.regions {
		r := &p.regions[i]
		for r.count < r.Min {
			hexes := p.unused(r.hexes)
			if len(hexes) == 0 {
				p.problems.report("deposit region %q has room for %d deposits, but needs %d", r.Key, r.count, r.Min)
				break
			}
			r.count++
			p.place(string(r.Good), r.hidden, hexes)
		}
	}
}

// placeRest may place fewer than the balance content asks for, if the regions have no room left.
func (p *placer) placeRest() {
	everywhere := func(hexes []Hex) []Hex { return hexes }
	for key := range p.world.content.Goods.All() {
		ofGood := func(r *depositRegion) bool { return string(r.Good) == key }
		var count int64
		for i := range p.regions {
			if ofGood(&p.regions[i]) {
				count += p.regions[i].count
			}
		}
		wanted, _ := p.world.content.Balance.Get(content.DepositCountPrefix + key)
		for ; count < wanted.Value; count++ {
			if !p.placeByWeight(ofGood, everywhere) {
				break
			}
		}
	}
}
