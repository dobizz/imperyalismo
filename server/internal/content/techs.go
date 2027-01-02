package content

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	// StartYear is the year in which every match begins. Nothing newer is known at the start.
	StartYear = 1500
	// EndYear is the last year of a match. A later technology could never be used.
	EndYear = 1800
)

// Branches of technology.
const (
	BranchAgriculture = "agriculture"
	BranchIndustry    = "industry"
	BranchSeafaring   = "seafaring"
	BranchWarfare     = "warfare"
	BranchStatecraft  = "statecraft"
)

var techBranches = []string{BranchAgriculture, BranchIndustry, BranchSeafaring, BranchWarfare, BranchStatecraft}

// TechValuePrefix and the key of a technology form the key of the balance number that holds its value
// in points. Points only compare technologies: they are how starting packages are balanced.
const TechValuePrefix = "tech_value_"

// packageTolerance is how much more the best starting package may be worth than the poorest, in percent.
const packageTolerance = 5

// Tech is a technology.
type Tech struct {
	Header
	Historical
	// Text tells players what the technology was, or is empty.
	Text string `content:"text,optional"`
	// Branch is one of the Branch constants.
	Branch string `content:"branch"`
	// AvailableFrom is the historical year before which nothing can unlock the technology. A negative
	// year is BC: -500 is 500 BC. There is no year 0.
	AvailableFrom int64 `content:"available_from"`
	// Common is set if every nation knows the technology at the start. The other numbers in the
	// content already include what everyone knows, so it has no effects.
	Common bool `content:"common,optional"`
	// Prerequisites are the technologies that a nation must know first.
	Prerequisites []TechRef    `content:"prerequisites,optional"`
	Effects       []TechEffect `content:"effects,optional"`
}

func (t Tech) validate() []violation {
	var out []violation
	if !slices.Contains(techBranches, t.Branch) {
		out = append(out, violation{"branch", "must be " + strings.Join(techBranches, ", ")})
	}
	if t.AvailableFrom == 0 || t.AvailableFrom > EndYear {
		out = append(out, violation{"available_from", fmt.Sprintf("must be a year up to %d, negative for BC and never 0", EndYear)})
	}
	if t.Common && len(t.Effects) > 0 {
		out = append(out, violation{"effects", "not allowed on a common technology, which changes nothing between nations"})
	}
	seen := map[TechEffect]bool{}
	for i, e := range t.Effects {
		e.Percent = 0 // two percentages for the same thing should be one
		if seen[e] {
			out = append(out, violation{"effects", fmt.Sprintf("item %d changes the same thing as an earlier one", i)})
		}
		seen[e] = true
	}
	return out
}

// Kinds of effect.
const (
	// TechEffectUnlockUnit lets the nation recruit Unit.
	TechEffectUnlockUnit = "unlock_unit"
	// TechEffectUnlockBuilding lets the nation construct Building.
	TechEffectUnlockBuilding = "unlock_building"
	// TechEffectBalance changes the balance number Number for the nation by Percent. Only a number that
	// can differ between nations is allowed.
	TechEffectBalance = "balance"
	// TechEffectOutput changes how much of Good the nation's buildings extract or make by Percent. The
	// labour and the inputs stay the same.
	TechEffectOutput = "output"
	// TechEffectUnit changes Stat of all units of Class by Percent.
	TechEffectUnit = "unit"
)

// What an [TechEffectUnit] can change. Each is a field of [Unit]; the cost covers money and goods.
const (
	StatCost        = "cost"
	StatUpkeep      = "upkeep"
	StatRecruitTime = "recruit_time"
	StatStrength    = "strength"
	StatSpeed       = "speed"
)

var unitStats = []string{StatCost, StatUpkeep, StatRecruitTime, StatStrength, StatSpeed}

// The limits of [TechEffect.Percent].
const (
	minEffectPercent = -50
	maxEffectPercent = 100
)

// nationNumbers are the balance numbers that an [TechEffectBalance] may change. The others are rules of the
// match, which are the same for everyone.
var nationNumbers = []string{
	"capacity_base", "credit_limit_hours", "research_cost_percent", "tariff_income_percent", "tax_per_population",
	"training_artisan_money", "training_master_money", "transport_per_merchant_ship", "transport_per_wagon",
}

// TechEffect is something that a technology does for the nation that knows it. The kind decides which of the
// other fields it has.
//
// If several effects change the same number, their percentages are added and applied once to the
// original number: +10 and +20 make 130%, not 132%. The result is rounded down.
type TechEffect struct {
	// Kind is one of the TechEffect constants.
	Kind     string      `content:"kind"`
	Unit     UnitRef     `content:"unit,optional"`
	Building BuildingRef `content:"building,optional"`
	Number   BalanceRef  `content:"number,optional"`
	Good     GoodRef     `content:"good,optional"`
	// Class is one of the Class constants.
	Class string `content:"class,optional"`
	// Stat is one of the Stat constants.
	Stat string `content:"stat,optional"`
	// Percent is the change: 10 is a tenth more and -10 a tenth less.
	Percent int64 `content:"percent,optional"`
}

// techEffectFields lists the fields that each kind of effect has. Any other field is an error.
var techEffectFields = map[string][]string{
	TechEffectUnlockUnit:     {"unit"},
	TechEffectUnlockBuilding: {"building"},
	TechEffectBalance:        {"number", "percent"},
	TechEffectOutput:         {"good", "percent"},
	TechEffectUnit:           {"class", "stat", "percent"},
}

func (e TechEffect) validate() []violation {
	fields, ok := techEffectFields[e.Kind]
	if !ok {
		return []violation{{"kind", "must be unlock_unit, unlock_building, balance, output or unit"}}
	}
	var out []violation
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"unit", e.Unit != ""},
		{"building", e.Building != ""},
		{"number", e.Number != ""},
		{"good", e.Good != ""},
		{"class", e.Class != ""},
		{"stat", e.Stat != ""},
		{"percent", e.Percent != 0},
	} {
		switch wanted := slices.Contains(fields, f.name); {
		case wanted && !f.set:
			out = append(out, violation{f.name, fmt.Sprintf("needed, and not 0, for an effect of kind %s", e.Kind)})
		case !wanted && f.set:
			out = append(out, violation{f.name, "not allowed for an effect of kind " + e.Kind})
		}
	}
	if len(out) > 0 {
		return out
	}
	if e.Percent < minEffectPercent || e.Percent > maxEffectPercent {
		out = append(out, violation{"percent", fmt.Sprintf("must be from %d to %d", minEffectPercent, maxEffectPercent)})
	}
	if e.Kind == TechEffectBalance && !slices.Contains(nationNumbers, string(e.Number)) {
		out = append(out, violation{"number", "must be " + strings.Join(nationNumbers, ", ")})
	}
	if e.Kind == TechEffectUnit && !slices.Contains(unitClasses, e.Class) {
		out = append(out, violation{"class", "must be " + strings.Join(unitClasses, ", ")})
	}
	if e.Kind == TechEffectUnit && !slices.Contains(unitStats, e.Stat) {
		out = append(out, violation{"stat", "must be " + strings.Join(unitStats, ", ")})
	}
	return out
}

// StartingTechs returns what a nation knows at the start in ascending key order: common, regional and
// its head start.
func (s *Set) StartingTechs(n Nation) []TechRef {
	known := slices.Clone(n.Regional)
	if n.HeadStart != "" {
		known = append(known, n.HeadStart)
	}
	for key, t := range s.Techs.All() {
		if t.Common {
			known = append(known, TechRef(key))
		}
	}
	slices.Sort(known)
	return slices.Compact(known)
}

// checkTechs reports technologies that do not fit each other, the other content or the start.
func (l *loader) checkTechs(set *Set) {
	l.checkPrerequisites(set)
	l.checkUnlocks(set)
	l.checkEffectNumbers(set)
	l.checkTechValues(set)
	l.checkStartingTechs(set)
}

// checkPrerequisites rejects loops, which nobody could ever enter, and prerequisites that are not yet
// available when the technology is.
func (l *loader) checkPrerequisites(set *Set) {
	leadsTo := func(from, to string) bool {
		seen := map[string]bool{from: true}
		for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
			if queue[0] == to {
				return true
			}
			t, _ := set.Techs.Get(queue[0])
			for _, next := range t.Prerequisites {
				if key := string(next); !seen[key] {
					seen[key] = true
					queue = append(queue, key)
				}
			}
		}
		return false
	}
	for key, t := range set.Techs.All() {
		at := l.keys[KindTechs][key]
		for i, ref := range t.Prerequisites {
			if leadsTo(string(ref), key) {
				l.report(at, "prerequisites[%d]: a loop leads from %q back to %q", i, ref, key)
			}
			if p, _ := set.Techs.Get(string(ref)); p.AvailableFrom > t.AvailableFrom {
				l.report(at, "prerequisites[%d]: %q is available from %d, later than %d", i, ref, p.AvailableFrom, t.AvailableFrom)
			}
		}
	}
}

// checkUnlocks checks that technologies and what they unlock name each other, so that a reader of either
// sees the whole truth.
func (l *loader) checkUnlocks(set *Set) {
	type unlock struct {
		tech TechRef
		kind Kind
		key  string
	}
	unlocks := map[unlock]bool{}
	for key, t := range set.Techs.All() {
		for i, e := range t.Effects {
			u, required := unlock{tech: TechRef(key)}, []TechRef(nil)
			switch e.Kind {
			case TechEffectUnlockUnit:
				unit, _ := set.Units.Get(string(e.Unit))
				u.kind, u.key, required = KindUnits, unit.Key, unit.Requires
			case TechEffectUnlockBuilding:
				building, _ := set.Buildings.Get(string(e.Building))
				u.kind, u.key, required = KindBuildings, building.Key, building.Requires
			default:
				continue
			}
			unlocks[u] = true
			if !slices.Contains(required, u.tech) {
				l.report(l.keys[KindTechs][key], "effects[%d]: %q in %s does not require this technology", i, u.key, u.kind)
			}
		}
	}
	check := func(kind Kind, key string, requires []TechRef) {
		for i, tech := range requires {
			if !unlocks[unlock{tech, kind, key}] {
				l.report(l.keys[kind][key], "requires[%d]: %q has no effect that unlocks this", i, tech)
			}
		}
	}
	for key, u := range set.Units.All() {
		check(KindUnits, key, u.Requires)
	}
	for key, b := range set.Buildings.All() {
		check(KindBuildings, key, b.Requires)
	}
}

// checkEffectNumbers checks that a change of a balance number is a whole number. Some are small, so
// rounding could turn an effect into nothing.
func (l *loader) checkEffectNumbers(set *Set) {
	for key, t := range set.Techs.All() {
		for i, e := range t.Effects {
			if e.Kind != TechEffectBalance {
				continue
			}
			if p, _ := set.Balance.Get(string(e.Number)); p.Value%100*e.Percent%100 != 0 {
				l.report(l.keys[KindTechs][key], "effects[%d]: %d%% of %q, which is %d, is not a whole number", i, e.Percent, p.Key, p.Value)
			}
		}
	}
}

// checkTechValues checks that each technology has a value above zero, and that no value is left over.
func (l *loader) checkTechValues(set *Set) {
	for key := range set.Techs.All() {
		if _, ok := set.Balance.Get(TechValuePrefix + key); !ok {
			l.report(l.keys[KindTechs][key], "the balance needs %q", TechValuePrefix+key)
		}
	}
	for key, p := range set.Balance.All() {
		tech, ok := strings.CutPrefix(key, TechValuePrefix)
		if !ok {
			continue
		}
		at := l.keys[KindBalance][key]
		if _, ok := set.Techs.Get(tech); !ok {
			l.report(at, "key: no entry %q in techs", tech)
		}
		if p.Value <= 0 {
			l.report(at, "value: a technology must be worth more than 0")
		}
	}
}

// checkStartingTechs checks the common and regional technologies and the head starts.
func (l *loader) checkStartingTechs(set *Set) {
	for key, t := range set.Techs.All() {
		if !t.Common {
			continue
		}
		at := l.keys[KindTechs][key]
		if t.AvailableFrom > StartYear {
			l.report(at, "common: not known in %d, because it is available from %d", StartYear, t.AvailableFrom)
		}
		for i, ref := range t.Prerequisites {
			if p, _ := set.Techs.Get(string(ref)); !p.Common {
				l.report(at, "prerequisites[%d]: %q must be common too", i, ref)
			}
		}
	}
	type start struct {
		nation string
		value  int64
	}
	var packages []start
	firstWith := map[TechRef]string{} // the nation that has each head start
	for key, n := range set.Nations.All() {
		at := l.keys[KindNations][key]
		known := set.StartingTechs(n)
		value := int64(0)
		check := func(field string, ref TechRef) {
			t, _ := set.Techs.Get(string(ref))
			if t.Common {
				l.report(at, "%s: %q is common, so every nation has it already", field, ref)
			}
			if t.AvailableFrom > StartYear {
				l.report(at, "%s: %q is not known in %d, because it is available from %d", field, ref, StartYear, t.AvailableFrom)
			}
			for _, p := range t.Prerequisites {
				if !slices.Contains(known, p) {
					l.report(at, "%s: %q needs %q, which the nation does not know at the start", field, ref, p)
				}
			}
			p, _ := set.Balance.Get(TechValuePrefix + string(ref))
			value += p.Value
		}
		for i, ref := range n.Regional {
			check(fmt.Sprintf("regional[%d]", i), ref)
		}
		if n.HeadStart == "" {
			continue
		}
		check("head_start", n.HeadStart)
		if other, taken := firstWith[n.HeadStart]; taken {
			l.report(at, "head_start: %q is already the head start of %q", n.HeadStart, other)
		} else {
			firstWith[n.HeadStart] = key
		}
		packages = append(packages, start{key, value})
	}
	for key, n := range set.Nations.All() {
		for i, ref := range n.Regional {
			if owner, ok := firstWith[ref]; ok {
				l.report(l.keys[KindNations][key], "regional[%d]: %q is the head start of %q, so no nation may have it as well", i, ref, owner)
			}
		}
	}
	if len(packages) == 0 {
		return
	}
	byValue := func(a, b start) int { return cmp.Compare(a.value, b.value) }
	least, most := slices.MinFunc(packages, byValue), slices.MaxFunc(packages, byValue)
	if most.value*100 > least.value*(100+packageTolerance) {
		l.report(l.keys[KindNations][most.nation], "the starting technologies are worth %d, over %d%% more than the %d of %q",
			most.value, packageTolerance, least.value, least.nation)
	}
}
