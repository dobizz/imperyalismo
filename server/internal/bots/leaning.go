package bots

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// LeaningPrefix is how the balance numbers of all leanings begin. The leaning and the name of a number of a level follow.
const LeaningPrefix = "leaning_"

// LevelFor returns how a level plays a nation: like [LevelOf], with the numbers that the leaning of the nation shifts. A
// shifted number stays within the limits that it has for every level, and what a level does not do at all it does not learn. The interval is never shifted.
func LevelFor(set *content.Set, name, nation string) (Level, error) {
	l, err := LevelOf(set, name)
	n, ok := set.Nations.Get(nation)
	if !ok || n.Leaning.Kind == "" {
		return l, err
	}
	for _, x := range numbers {
		if p, ok := set.Balance.Get(LeaningPrefix + n.Leaning.Kind + "_" + x.name); ok && x.name != interval {
			if at := x.of(&l); *at != 0 || !x.skill {
				*at = min(max(*at+p.Value, x.least), x.most)
			}
		}
	}
	return l, err
}

// checkLeanings returns an error if a leaning shifts nothing, or a balance number of a leaning shifts nothing.
func checkLeanings(set *content.Set) error {
	known := map[string]string{}
	for _, kind := range content.Leanings {
		for _, x := range numbers {
			if x.name != interval {
				known[LeaningPrefix+kind+"_"+x.name] = kind
			}
		}
	}
	var problems []error
	shifts := map[string]bool{}
	for key, p := range set.Balance.All() {
		if !strings.HasPrefix(key, LeaningPrefix) {
			continue
		}
		if known[key] == "" || p.Value == 0 {
			problems = append(problems, fmt.Errorf("%w: %s = %d shifts nothing", ErrLevels, key, p.Value))
		}
		shifts[known[key]] = true
	}
	for _, kind := range slices.Sorted(slices.Values(content.Leanings)) {
		if !shifts[kind] {
			problems = append(problems, fmt.Errorf("%w: no number of the leaning %s", ErrLevels, kind))
		}
	}
	return errors.Join(problems...)
}
