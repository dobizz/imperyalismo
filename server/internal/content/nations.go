package content

import "iter"

// MostMinorNations is how many minor nations the content can have. With the 16 seats of a match that makes 63
// nations, as many as the rules of diplomacy have room for.
const MostMinorNations = 47

// Playable iterates over the nations that a player can have, in the order of their keys.
func (s *Set) Playable() iter.Seq2[string, Nation] {
	return func(yield func(string, Nation) bool) {
		for key, n := range s.Nations.All() {
			if !n.Minor && !yield(key, n) {
				return
			}
		}
	}
}

// checkNations reports too many minor nations, and land of a minor nation that another nation has too. That
// two playable nations share no land is checked where a world is built.
func (l *loader) checkNations(set *Set) {
	minors := 0
	owners := map[ProvinceRef]string{}
	for key, n := range set.Playable() {
		for _, p := range n.Provinces {
			owners[p] = key
		}
	}
	for key, n := range set.Nations.All() {
		if !n.Minor {
			continue
		}
		at := l.keys[KindNations][key]
		if minors++; minors == MostMinorNations+1 {
			l.report(at, "minor: there can be at most %d minor nations", MostMinorNations)
		}
		for i, p := range n.Provinces {
			if other, taken := owners[p]; taken {
				l.report(at, "provinces[%d]: %q belongs to %q", i, p, other)
			}
			owners[p] = key
		}
	}
}
