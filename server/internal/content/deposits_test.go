package content

import (
	"testing"
)

func TestDepositRegionRules(t *testing.T) {
	const (
		goods = "- {key: silk, name: S, tier: raw, deposit: visible}\n- {key: wood, name: W, tier: raw}\n"
		camps = "- {key: camp, name: C, cost: {money: 1}, build_time: 1, extracts: [{good: silk, amount: 1, labour: 1}]}\n" +
			"- {key: hut, name: H, cost: {money: 1}, build_time: 1, extracts: [{good: wood, amount: 1, labour: 1}]}\n"
		places = "- {key: land, name: L, sources: [Test], type: land, culture: test, town: {name: T, row: 1, col: 1}, tiles: [{row: 1, col: 1, terrain: p}]}\n" +
			"- {key: sea, name: S, sources: [Test], type: sea, tiles: [{row: 1, col: 2, terrain: c}]}\n"
		start = "- {key: r, name: R, sources: [Test], "
		valid = start + "good: silk, provinces: [land], weight: 1, min: 1, max: 2}\n"
	)
	const at = "map/deposits/a.yaml:1: "
	tests := []struct {
		name, region, balance string
		want                  []string
	}{
		{"valid", valid, "deposits_silk, value: 2", nil},
		{"valid zero", start + "good: silk, provinces: [land], weight: 0, min: 0, max: 0}\n", "deposits_silk, value: 0", nil},
		{"no source", "- {key: r, name: R, good: silk, provinces: [land], weight: 1, min: 1, max: 2}\n", "deposits_silk, value: 2", []string{at + `missing field "sources"`}},
		{"negative weight", start + "good: silk, provinces: [land], weight: -1, min: 0, max: 1}\n", "deposits_silk, value: 1", []string{at + "weight: must be from 0 to 1000"}},
		{"large weight", start + "good: silk, provinces: [land], weight: 1001, min: 0, max: 1}\n", "deposits_silk, value: 1", []string{at + "weight: must be from 0 to 1000"}},
		{"negative minimum", start + "good: silk, provinces: [land], weight: 1, min: -1, max: 1}\n", "deposits_silk, value: 1", []string{at + "min: must not be negative"}},
		{"maximum below minimum", start + "good: silk, provinces: [land], weight: 1, min: 2, max: 1}\n", "deposits_silk, value: 1", []string{at + "max: must be from min to 1000"}},
		{"weight without room", start + "good: silk, provinces: [land], weight: 1, min: 0, max: 0}\n", "deposits_silk, value: 0", []string{at + "max: must be 0 exactly when the weight is 0"}},
		{"room without weight", start + "good: silk, provinces: [land], weight: 0, min: 0, max: 1}\n", "deposits_silk, value: 0", []string{at + "max: must be 0 exactly when the weight is 0"}},
		{"good that grows", start + "good: wood, provinces: [land], weight: 1, min: 0, max: 1}\n", "deposits_wood, value: 1", []string{at + `good: "wood" needs no deposit`}},
		{"unknown good", start + "good: gold, provinces: [land], weight: 1, min: 0, max: 1}\n", "deposits_silk, value: 1", []string{at + `good: no entry "gold" in goods`}},
		{"unknown province", start + "good: silk, provinces: [moon], weight: 1, min: 0, max: 1}\n", "deposits_silk, value: 1", []string{at + `provinces[0]: no entry "moon" in map`}},
		{"sea zone", start + "good: silk, provinces: [land, sea], weight: 1, min: 0, max: 1}\n", "deposits_silk, value: 1", []string{at + `provinces[1]: "sea" is a sea zone`}},
		{"province in two regions", valid + "- {key: q, name: Q, sources: [Test], good: silk, provinces: [land], weight: 1, min: 0, max: 1}\n", "deposits_silk, value: 2", []string{at + `provinces[0]: "land" is already in the region "q" of the same good`}},
		{"no number", valid, "other, value: 2", []string{`goods/a.yaml:1: "silk" has deposit regions, so the balance needs "deposits_silk"`}},
		{"number too low", valid, "deposits_silk, value: 0", []string{`balance/a.yaml:1: value: the regions of "silk" allow from 1 to 2 deposits, not 0`}},
		{"number too high", valid, "deposits_silk, value: 3", []string{`balance/a.yaml:1: value: the regions of "silk" allow from 1 to 2 deposits, not 3`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := files("goods/a.yaml", goods, "buildings/a.yaml", camps, "map/a.yaml", places,
				"map/deposits/a.yaml", tt.region, "balance/a.yaml", "- {key: "+tt.balance+"}\n")
			if tt.want == nil {
				if set := mustLoad(t, fsys); set.Deposits.Len() != 1 || set.Map.Len() != 2 {
					t.Errorf("%d regions and %d provinces, want 1 and 2", set.Deposits.Len(), set.Map.Len())
				}
				return
			}
			wantProblems(t, fsys, tt.want...)
		})
	}
}

// TestRepositoryDeposits checks that every good that needs a deposit has somewhere to appear.
func TestRepositoryDeposits(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	placed := map[GoodRef]bool{}
	for _, r := range set.Deposits.All() {
		placed[r.Good] = placed[r.Good] || r.Weight > 0
	}
	for key, good := range set.Goods.All() {
		if placed[GoodRef(key)] != (good.Deposit != "") {
			t.Errorf("%s: has regions = %v, deposit = %q", key, placed[GoodRef(key)], good.Deposit)
		}
	}
}

// TestRepositoryHasNoAmericanHorses checks world-and-history.md: the Americas have no horses until
// they are traded.
func TestRepositoryHasNoAmericanHorses(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	absent, ok := set.Deposits.Get("horses_americas")
	if !ok || absent.Weight != 0 {
		t.Fatalf("horses_americas = %+v, want a region of weight 0", absent)
	}
	barred := map[ProvinceRef]bool{}
	for _, ref := range absent.Provinces {
		barred[ref] = true
	}
	// The towns from the Aleutians to Brazil and Newfoundland, by map column.
	const west, east = 1, 134
	count := 0
	for key, p := range set.Map.All() {
		if p.Type != ProvinceLand || p.Town.Col < west || p.Town.Col > east {
			continue
		}
		count++
		if !barred[ProvinceRef(key)] {
			t.Errorf("%s may have horses", key)
		}
	}
	if count < 80 {
		t.Errorf("checked %d provinces, want all of the Americas", count)
	}
}
