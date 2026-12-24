package content

// River is a navigable river or canal, as the provinces that it crosses. Provinces that follow each other on
// it are linked for transport.
type River struct {
	Header
	Historical
	// Provinces are land provinces in order along the river, each next to the one before it.
	Provinces []ProvinceRef `content:"provinces"`
}

// checkRivers reports rivers that do not fit the map.
func (l *loader) checkRivers(set *Set) {
	if set.Rivers.Len() == 0 {
		return
	}
	neighbours := adjacentProvinces(set)
	for key, r := range set.Rivers.All() {
		at := l.keys[KindRivers][key]
		if len(r.Provinces) < 2 {
			l.report(at, "provinces: a river links at least two")
		}
		for i, ref := range r.Provinces {
			if province, _ := set.Map.Get(string(ref)); province.Type != ProvinceLand {
				l.report(at, "provinces[%d]: %q is a sea zone", i, ref)
			}
			if i > 0 && !neighbours[[2]ProvinceRef{r.Provinces[i-1], ref}] {
				l.report(at, "provinces[%d]: %q is not next to %q", i, ref, r.Provinces[i-1])
			}
		}
	}
}

// adjacentProvinces returns the pairs of provinces that have hexes next to each other, in both orders.
func adjacentProvinces(set *Set) map[[2]ProvinceRef]bool {
	at := map[[2]int64]ProvinceRef{} // By row and column.
	for key, p := range set.Map.All() {
		for _, run := range p.Tiles {
			for i := range len(run.Terrain) {
				at[[2]int64{run.Row, run.Col + int64(i)}] = ProvinceRef(key)
			}
		}
	}
	pairs := map[[2]ProvinceRef]bool{}
	for hex, province := range at { // The order does not matter, because the result is a set.
		row, col := hex[0], hex[1]
		shift := row % 2 // Odd rows lie half a hex further east.
		// Every pair is found from one side, by looking east and south.
		for _, next := range [3][2]int64{{row, col + 1}, {row + 1, col - 1 + shift}, {row + 1, col + shift}} {
			next[1] = (next[1] + MapWidth) % MapWidth
			if other, ok := at[next]; ok && other != province {
				pairs[[2]ProvinceRef{province, other}] = true
				pairs[[2]ProvinceRef{other, province}] = true
			}
		}
	}
	return pairs
}
