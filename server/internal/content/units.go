package content

import (
	"slices"
	"strings"
)

// Balance numbers called matchup_<attacker>_<defender> hold the strength of one class against another,
// in percent. A pair without a number is 100.
const (
	MatchupPrefix = "matchup_"
	// MatchupFort stands for a fortified town among the classes.
	MatchupFort = "fort"
)

const evenMatchup = 100

// checkUnits reports matchups that name no class, and classes of units that nothing is strong against.
func (l *loader) checkUnits(set *Set) {
	sides := append(slices.Clone(unitClasses), MatchupFort)
	strong := map[string][]string{} // by defender
	for key, p := range set.Balance.All() {
		pair, ok := strings.CutPrefix(key, MatchupPrefix)
		if !ok {
			continue
		}
		attacker, defender, _ := strings.Cut(pair, "_")
		at := l.keys[KindBalance][key]
		if !slices.Contains(sides, attacker) || !slices.Contains(sides, defender) {
			l.report(at, "key: %q must name two of %s", key, strings.Join(sides, ", "))
		} else if p.Value <= 0 {
			l.report(at, "value: a matchup must be greater than 0")
		} else if p.Value > evenMatchup {
			strong[defender] = append(strong[defender], attacker)
		}
	}
	present := map[string]bool{}
	for _, b := range set.Buildings.All() {
		if b.Role == RoleFort {
			present[MatchupFort] = true
		}
	}
	for _, u := range set.Units.All() {
		present[u.Class] = true
	}
	for key, u := range set.Units.All() {
		if u.Class != "" && !slices.ContainsFunc(strong[u.Class], func(c string) bool { return present[c] }) {
			l.report(l.keys[KindUnits][key], "class: nothing in the content is strong against %s", u.Class)
		}
	}
}
