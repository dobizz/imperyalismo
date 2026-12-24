package content

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	unitNumbers = "cost: {money: 1}, population: 1, recruit_time: 1, upkeep: 1, food: 1, speed: 1, vision: 1, strength: 1"
	unitGoods   = "- {key: x, name: X, tier: raw}\n"
	unitCamp    = "- {key: camp, name: C, cost: {money: 1}, build_time: 1, extracts: [{good: x, amount: 1, labour: 1}]}\n"
	selfCounter = "- {key: matchup_infantry_infantry, value: 101}\n"
)

func TestUnitRules(t *testing.T) {
	without := func(field string) string { return strings.Replace(unitNumbers, field+": 1", field+": 0", 1) }
	const tooSmall = ": must be greater than 0 for a military unit"
	tests := []struct {
		name, fields string
		want         []string
	}{
		{"civilian", "vision: 2", nil},
		{"soldier", "class: infantry, " + unitNumbers + ", supplies: [{good: x, amount: 1}], requires: [guns, drill]", nil},
		{"civilian with a negative number", "speed: -1", []string{"speed: must not be negative"}},
		{"unknown class", "class: magic, " + unitNumbers, []string{
			"class: must be infantry, ranged, cavalry, artillery, navy, transport",
		}},
		{"no cost", "class: infantry, " + strings.TrimPrefix(unitNumbers, "cost: {money: 1}, "), []string{"cost: a military unit needs a cost"}},
		{"no population", "class: infantry, " + without("population"), []string{"population" + tooSmall}},
		{"no recruit time", "class: infantry, " + without("recruit_time"), []string{"recruit_time" + tooSmall}},
		{"no upkeep", "class: infantry, " + without("upkeep"), []string{"upkeep" + tooSmall}},
		{"no food", "class: infantry, " + without("food"), []string{"food" + tooSmall}},
		{"no speed", "class: infantry, " + without("speed"), []string{"speed" + tooSmall}},
		{"no vision", "class: infantry, " + without("vision"), []string{"vision" + tooSmall}},
		{"no strength", "class: infantry, " + without("strength"), []string{"strength" + tooSmall}},
		{"unknown good in the cost", "cost: {money: 1, goods: [{good: people, amount: 1}]}", []string{`cost.goods[0].good: no entry "people" in goods`}},
		{"unknown good in the supplies", "supplies: [{good: people, amount: 1}]", []string{`supplies[0].good: no entry "people" in goods`}},
		{"repeated supplies", "supplies: [{good: x, amount: 1}, {good: x, amount: 1}]", []string{`supplies: good "x" is listed more than once`}},
		{"bad requirement", "requires: [bows]", []string{`requires[0]: no entry "bows" in techs`}},
		{"carrying ship", "class: transport, carries: 5, " + unitNumbers, nil},
		{"soldier that carries", "class: infantry, carries: 1, " + unitNumbers, []string{"carries: only a ship can carry units"}},
		{"carries too many", "class: transport, carries: 21, " + unitNumbers, []string{"carries: must be from 0 to 20"}},
		{"carries less than nothing", "class: transport, carries: -1, " + unitNumbers, []string{"carries: must be from 0 to 20"}},
		{"repeated requirement", "requires: [guns, guns]", []string{`requires[1]: "guns" is listed more than once`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := files("goods/a.yaml", unitGoods, "buildings/a.yaml", unitCamp, "balance/a.yaml",
				selfCounter+"- {key: matchup_transport_transport, value: 101}\n",
				"units/a.yaml", "- {key: a, name: A, "+tt.fields+"}")
			if strings.Contains(tt.fields, "requires: [guns") {
				maps.Copy(fsys, techFiles(
					"- {key: guns, effects: [{kind: unlock_unit, unit: a}]}", "- {key: drill, effects: [{kind: unlock_unit, unit: a}]}"))
			}
			if tt.want == nil {
				mustLoad(t, fsys)
				return
			}
			want := make([]string, 0, len(tt.want))
			for _, w := range tt.want {
				want = append(want, "units/a.yaml:1: "+w)
			}
			wantProblems(t, fsys, want...)
		})
	}
}

func TestMatchupRules(t *testing.T) {
	const (
		foot   = "- {key: foot, name: F, class: infantry, " + unitNumbers + "}\n"
		horse  = "- {key: horse, name: H, class: cavalry, " + unitNumbers + "}\n"
		ship   = "- {key: ship, name: S, class: navy, " + unitNumbers + "}\n"
		fort   = "- {key: fort, name: F, cost: {money: 1}, build_time: 1, role: fort}\n"
		number = "- {key: matchup_"
	)
	tests := []struct {
		name, units, buildings, balance string
		want                            []string
	}{
		{"both have counters", foot + horse, "", number + "infantry_cavalry, value: 150}\n" + number + "cavalry_infantry, value: 101}\n", nil},
		{"fort counters ships", ship, fort, number + "fort_navy, value: 150}\n", nil},
		{"no fort in the content", ship, "", number + "fort_navy, value: 150}\n", []string{"units/a.yaml:1: class: nothing in the content is strong against navy"}},
		{"counter without units", foot, "", number + "ranged_infantry, value: 150}\n", []string{"units/a.yaml:1: class: nothing in the content is strong against infantry"}},
		{"even match", foot, "", number + "infantry_infantry, value: 100}\n", []string{"units/a.yaml:1: class: nothing in the content is strong against infantry"}},
		{"unknown attacker", "", "", number + "magic_navy, value: 150}\n", []string{`balance/a.yaml:1: key: "matchup_magic_navy" must name two of infantry, ranged, cavalry, artillery, navy, transport, fort`}},
		{"no defender", "", "", number + "navy, value: 150}\n", []string{`balance/a.yaml:1: key: "matchup_navy" must name two of infantry, ranged, cavalry, artillery, navy, transport, fort`}},
		{"zero", "", "", number + "navy_fort, value: 0}\n", []string{"balance/a.yaml:1: value: a matchup must be greater than 0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pairs := []string{"balance/a.yaml", tt.balance}
			if tt.units != "" {
				pairs = append(pairs, "units/a.yaml", tt.units)
			}
			if tt.buildings != "" {
				pairs = append(pairs, "buildings/a.yaml", tt.buildings)
			}
			if tt.want == nil {
				mustLoad(t, files(pairs...))
				return
			}
			wantProblems(t, files(pairs...), tt.want...)
		})
	}
}

// TestRepositoryUnits checks the units against the table in gameplay.md. The full list is here so that
// nobody adds a unit without a look at the rules on difficult history: enslaved people are never one.
func TestRepositoryUnits(t *testing.T) {
	want := map[string]string{
		ClassInfantry:  "line_infantry musketeers pikemen swordsmen",
		ClassRanged:    "archers arquebusiers crossbowmen skirmishers",
		ClassCavalry:   "dragoons hussars lancers light_horse",
		ClassArtillery: "bombards catapults field_guns",
		ClassNavy:      "carracks frigates galleons galleys junks ships_of_the_line",
		ClassTransport: "merchant_ships",
	}
	set := mustLoad(t, repositoryFS(t))
	var needsGunpowder func(techs []TechRef) bool
	needsGunpowder = func(techs []TechRef) bool {
		return slices.ContainsFunc(techs, func(ref TechRef) bool {
			tech, _ := set.Techs.Get(string(ref))
			return ref == "gunpowder" || needsGunpowder(tech.Prerequisites)
		})
	}
	got, free := map[string]string{}, map[string]bool{}
	for key, u := range set.Units.All() {
		got[u.Class] = strings.TrimSpace(got[u.Class] + " " + key)
		if len(u.Sources) == 0 {
			t.Errorf("%s has no source", key)
		}
		usesPowder := slices.ContainsFunc(slices.Concat(u.Cost.Goods, u.Supplies), func(i Ingredient) bool {
			return i.Good == "gunpowder" || i.Good == "cannon"
		})
		if usesPowder != needsGunpowder(u.Requires) {
			t.Errorf("%s: uses gunpowder or cannon = %v, but requires %v", key, usesPowder, u.Requires)
		}
		free[u.Class] = free[u.Class] || len(u.Requires) == 0
		if u.Naval() != (u.Class == ClassNavy || u.Class == ClassTransport) {
			t.Errorf("%s: Naval() = %v", key, u.Naval())
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("units = %v\nwant %v", got, want)
	}
	for class := range want {
		if !free[class] {
			t.Errorf("no %s unit can be recruited without a technology", class)
		}
	}
}

// TestRepositoryMatchups checks every "strong against" and "weak against" of gameplay.md.
func TestRepositoryMatchups(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	strong := []string{
		"infantry_cavalry", "ranged_infantry", "cavalry_ranged", "cavalry_artillery", "artillery_fort", "artillery_infantry",
		"navy_transport", "fort_navy",
	}
	weak := []string{
		"infantry_artillery", "ranged_cavalry", "cavalry_infantry", "artillery_cavalry", "navy_fort", "transport_navy",
	}
	for _, pair := range strong {
		if p, _ := set.Balance.Get(MatchupPrefix + pair); p.Value <= evenMatchup {
			t.Errorf("%s = %d, want more than 100", pair, p.Value)
		}
	}
	for _, pair := range weak {
		if p, _ := set.Balance.Get(MatchupPrefix + pair); p.Value <= 0 || p.Value >= evenMatchup {
			t.Errorf("%s = %d, want less than 100", pair, p.Value)
		}
	}
}
