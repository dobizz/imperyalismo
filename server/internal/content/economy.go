package content

import "slices"

// checkEconomy reports goods, buildings and recipes that do not work together. The entries must be
// valid by themselves and the tables sorted.
func (l *loader) checkEconomy(set *Set) {
	l.checkOrigins(set)
	l.checkLoops(set)
	l.checkObtainable(set)
}

// checkOrigins checks that natural goods are extracted and all others made, and that a building
// with several goods to extract has deposits to tell it which.
func (l *loader) checkOrigins(set *Set) {
	for key, b := range set.Buildings.All() {
		at := l.keys[KindBuildings][key]
		for i, e := range b.Extracts {
			good, _ := set.Goods.Get(string(e.Good))
			if !good.Natural() {
				l.report(at, "extracts[%d]: %q is a %s good, which only a recipe can make", i, e.Good, good.Tier)
			} else if len(b.Extracts) > 1 && good.Deposit == "" {
				l.report(at, "extracts[%d]: %q needs no deposit, so it must be the only good of its building", i, e.Good)
			}
		}
		for i, r := range b.Recipes {
			for _, out := range r.Outputs {
				if good, _ := set.Goods.Get(string(out.Good)); good.Natural() {
					l.report(at, "recipes[%d]: %q is a %s good, which a recipe cannot make", i, out.Good, good.Tier)
				}
			}
		}
	}
}

// checkLoops rejects every loop of recipes, even one that loses goods. Without loops, any set of
// recipe runs uses up some good that none of them makes, so goods never come from nothing.
//
// Multiplying the ratios around each loop would not prove this: a recipe with two outputs can feed
// two loops that each lose goods but gain together.
func (l *loader) checkLoops(set *Set) {
	madeFrom := map[GoodRef][]GoodRef{} // the direct products of each good
	for _, b := range set.Buildings.All() {
		for _, r := range b.Recipes {
			for _, in := range r.Inputs {
				for _, out := range r.Outputs {
					madeFrom[in.Good] = append(madeFrom[in.Good], out.Good)
				}
			}
		}
	}
	leadsTo := func(from, to GoodRef) bool {
		seen := map[GoodRef]bool{from: true}
		for queue := []GoodRef{from}; len(queue) > 0; queue = queue[1:] {
			if queue[0] == to {
				return true
			}
			for _, next := range madeFrom[queue[0]] {
				if !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		return false
	}
	for key, b := range set.Buildings.All() {
		for i, r := range b.Recipes {
			for _, in := range r.Inputs {
				for _, out := range r.Outputs {
					if leadsTo(out.Good, in.Good) {
						l.report(l.keys[KindBuildings][key], "recipes[%d]: a recipe loop leads from %q back to %q",
							i, out.Good, in.Good)
					}
				}
			}
		}
	}
}

// checkObtainable plays the economy forward from a nation with money and every kind of land, but no
// goods, and reports what it can never build or own.
func (l *loader) checkObtainable(set *Set) {
	goods, buildings := obtainable(set, nil)
	for key, b := range set.Buildings.All() {
		if buildings[key] {
			continue
		}
		for _, c := range b.Cost.Goods {
			if !goods[c.Good] {
				l.report(l.keys[KindBuildings][key], "can never be built, because its cost includes %q, which cannot be obtained first",
					c.Good)
			}
		}
	}
	for key := range set.Goods.All() {
		if !goods[GoodRef(key)] {
			l.report(l.keys[KindGoods][key], "%q can never be obtained from a building that can be built", key)
		}
	}
}

// obtainable returns the goods that a nation can obtain and the buildings it can construct if it
// starts with no goods and its land lacks the given ones.
func obtainable(set *Set, lacking map[GoodRef]bool) (goods map[GoodRef]bool, buildings map[string]bool) {
	goods, buildings = map[GoodRef]bool{}, map[string]bool{}
	haveAll := func(list []Ingredient) bool {
		return !slices.ContainsFunc(list, func(i Ingredient) bool { return !goods[i.Good] })
	}
	// Each round can only add, so it ends when a round adds nothing.
	for before := -1; before < len(goods)+len(buildings); {
		before = len(goods) + len(buildings)
		for key, b := range set.Buildings.All() {
			if !haveAll(b.Cost.Goods) {
				continue
			}
			buildings[key] = true
			for _, e := range b.Extracts {
				if !lacking[e.Good] {
					goods[e.Good] = true
				}
			}
			for _, r := range b.Recipes {
				if haveAll(r.Inputs) {
					for _, out := range r.Outputs {
						goods[out.Good] = true
					}
				}
			}
		}
	}
	return goods, buildings
}
