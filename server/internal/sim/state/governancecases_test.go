package state

import (
	"cmp"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The client estimates what another province would add to the load of a nation, with a calculation of its own.
// This file and web/src/features/governance/rules.test.ts check it against the same cases: what the server told
// before a province was ceded, and what it told after. After a change to the rules, the numbers or the map,
// run this test with -update-governance.

var updateGovernance = flag.Bool("update-governance", false, "write the shared governance cases again")

const governanceCasesFile = "../../../../web/src/features/governance/governanceCases.json"

type governanceCases struct {
	// Rules are named as in the catalogue.
	Rules map[string]int64 `json:"rules"`
	Cases []governanceCase `json:"cases"`
}

type governanceCase struct {
	Name string `json:"name"`
	// NationCulture and Culture are as in the catalogue.
	NationCulture string         `json:"nation_culture"`
	Own           []caseProvince `json:"own"`
	Before        caseGovernance `json:"before"`
	Candidate     caseCandidate  `json:"candidate"`
	Population    int64          `json:"population"`
	Added         caseLoad       `json:"added"`
	After         caseGovernance `json:"after"`
	LoadsAfter    map[string]int `json:"loads_after"`
}

type caseProvince struct {
	Province string `json:"province"`
	// Town is the hex of the town: row times the width of the map, plus column.
	Town    int      `json:"town"`
	Capital bool     `json:"capital"`
	Load    caseLoad `json:"load"`
}

type caseCandidate struct {
	Province string `json:"province"`
	Town     int    `json:"town"`
	Culture  string `json:"culture"`
}

type caseLoad struct {
	Base       uint32 `json:"base"`
	Population uint32 `json:"population"`
	Distance   uint32 `json:"distance"`
	New        uint32 `json:"new"`
	Culture    uint32 `json:"culture"`
}

type caseGovernance struct {
	Load          uint32 `json:"load"`
	Capacity      uint32 `json:"capacity"`
	Overextension uint32 `json:"overextension"`
	TaxEfficiency uint32 `json:"tax_efficiency"`
	ArmyUpkeep    uint32 `json:"army_upkeep"`
	UnrestPerHour int32  `json:"unrest_per_hour"`
}

func loadOf(p *pb.ProvinceEconomy) caseLoad {
	return caseLoad{p.GetLoadBase(), p.GetLoadPopulation(), p.GetLoadDistance(), p.GetLoadNew(), p.GetLoadCulture()}
}

// governanceOf is what the view says of a nation. Without unrest, every province has the same rate.
func governanceOf(v *pb.ViewSnapshot) caseGovernance {
	g := v.GetEconomy().GetGovernance()
	return caseGovernance{
		g.GetLoad(), g.GetCapacity(), g.GetOverextensionPercent(), g.GetTaxEfficiencyPercent(), g.GetArmyUpkeepPercent(),
		v.GetEconomy().GetProvinces()[0].GetUnrestPerHour(),
	}
}

// scenario is a province that a nation gets, and what was done to the nation before.
type scenario struct {
	name, nation, province string
	// crowd adds people to the capital, so many that the load is the capacity plus this. Nil adds none.
	crowd *int
	// people adds to the province that is ceded, in thousandths.
	people kernel.Quantity
	// lose takes provinces of the nation away first. "capital" stands for its capital. So a province of the
	// own culture can be one to get, and nothing is connected once the capital is gone.
	lose []string
}

func townIndex(t *testing.T, w *world.World, p world.Province) int {
	t.Helper()
	town, ok := w.Town(p.Town)
	if !ok {
		t.Fatalf("%s has no town", p.Key)
	}
	return town.Hex.Row()*world.Width + town.Hex.Col()
}

func makeGovernanceCase(t *testing.T, s scenario) governanceCase {
	t.Helper()
	config := fullMatch()
	other := "france"
	if s.nation == other {
		other = "england"
	}
	config.Seats = map[kernel.Seat]string{1: s.nation, 2: other}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	w := m.State().World
	nation, _ := m.State().Nation(1)
	rival, _ := m.State().Nation(2)
	n, _ := w.Nation(nation)
	var candidate world.Province
	for p := range w.Provinces() {
		if p.Key == s.province {
			candidate = p
		}
	}
	steps(t, m, 1)
	for _, key := range s.lose {
		lost := n.Capital
		for p := range w.Provinces() {
			if p.Key == key {
				lost = p.ID
			}
		}
		if err := m.State().Cede(lost, rival, m.Tick()); err != nil {
			t.Fatal(err)
		}
	}
	if at, _ := w.Province(candidate.ID); candidate.ID == 0 || at.Owner == nation {
		t.Fatalf("%s: %s cannot be ceded", s.name, s.province)
	}
	// The view follows a step. A province ceded at tick 0 would not count as new, so the first one comes first.
	view := func() *pb.ViewSnapshot {
		steps(t, m, m.Tick()+1)
		v, ok := m.View(1)
		if !ok {
			t.Fatal("no view")
		}
		return v
	}
	if s.crowd != nil {
		g := view().GetEconomy().GetGovernance()
		more := int(g.GetCapacity()) + *s.crowd - int(g.GetLoad())
		if err := m.State().Economy.Discharge(n.Capital, kernel.Quantity(more)*kernel.One); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.State().Economy.Discharge(candidate.ID, s.people); err != nil {
		t.Fatal(err)
	}

	set := config.Content
	nationContent, _ := set.Nations.Get(s.nation)
	provinceContent, _ := set.Map.Get(s.province)
	c := governanceCase{
		Name: s.name, NationCulture: nationContent.Culture,
		Candidate:  caseCandidate{s.province, townIndex(t, w, candidate), provinceContent.Culture},
		Population: int64(m.State().Economy.Population(candidate.ID) / kernel.One),
		LoadsAfter: map[string]int{},
	}
	before := view()
	c.Before = governanceOf(before)
	for _, p := range before.GetEconomy().GetProvinces() {
		for at := range w.Provinces() {
			if at.Key == p.GetProvince() {
				c.Own = append(c.Own, caseProvince{
					at.Key, townIndex(t, w, at), p.GetConnection() == pb.Connection_CONNECTION_CAPITAL, loadOf(p),
				})
			}
		}
	}
	slices.SortFunc(c.Own, func(a, b caseProvince) int { return cmp.Compare(a.Province, b.Province) })

	if err := m.State().Cede(candidate.ID, nation, m.Tick()); err != nil {
		t.Fatal(err)
	}
	after := view()
	c.After = governanceOf(after)
	for _, p := range after.GetEconomy().GetProvinces() {
		l := loadOf(p)
		c.LoadsAfter[p.GetProvince()] = int(l.Base + l.Population + l.Distance + l.New + l.Culture)
		if p.GetProvince() == s.province {
			c.Added = l
			// The estimate is for a province that is not connected.
			if p.GetConnection() != pb.Connection_CONNECTION_NO_LINK {
				t.Fatalf("%s: connected by %v", s.name, p.GetConnection())
			}
		}
	}
	// The client cannot know of a governor's seat in a foreign province, so none may be there.
	if c.After.Capacity != c.Before.Capacity {
		t.Fatalf("%s: the capacity changed", s.name)
	}
	return c
}

func makeGovernanceCases(t *testing.T) governanceCases {
	t.Helper()
	set := playersOnly()
	want := governanceCases{Rules: map[string]int64{}}
	for _, key := range []string{
		"load_per_province", "load_per_population", "load_distance_hexes", "load_new_province",
		"load_foreign_culture", "capacity_per_governor_seat", "tax_efficiency_minimum_percent",
		"overextension_per_unrest", "overextension_per_upkeep_percent", "unrest_rebellion",
		"start_population_province",
	} {
		n, ok := set.Balance.Get(key)
		if !ok {
			t.Fatalf("no number %s", key)
		}
		want.Rules[key] = n.Value
	}
	just, over := 0, 250
	for _, s := range []scenario{
		{name: "a province of the own culture", nation: "castile_and_aragon", province: "toledo", lose: []string{"capital", "toledo"}},
		{name: "a foreign culture, and people in part", nation: "england", province: "graz", people: 2_700},
		{name: "a nation that becomes overextended", nation: "england", province: "graz", crowd: &just},
		{name: "far beyond the least tax efficiency", nation: "castile_and_aragon", province: "graz", crowd: &over},
		{name: "across the wrap edge", nation: "japan", province: "acoma"},
		{name: "a lost capital, and a province that comes first", nation: "england", province: "aceh", lose: []string{"capital"}},
		{name: "a lost capital, and a province that comes later", nation: "england", province: "toledo", lose: []string{"capital"}},
	} {
		want.Cases = append(want.Cases, makeGovernanceCase(t, s))
	}
	return want
}

func TestGovernanceCases(t *testing.T) {
	t.Parallel()
	want := makeGovernanceCases(t)
	over, floor := want.Cases[2], want.Cases[3]
	if over.Before.Overextension != 0 || over.After.Overextension == 0 || floor.After.TaxEfficiency != 20 ||
		floor.Before.Overextension < 20 || floor.After.Overextension <= 80 {
		t.Errorf("the cases do not overextend: %+v %+v and %+v", over.Before, over.After, floor.After)
	}
	if *updateGovernance {
		data, err := json.MarshalIndent(want, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(governanceCasesFile, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(governanceCasesFile)
	if err != nil {
		t.Fatal(err)
	}
	var got governanceCases
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s is out of date", governanceCasesFile)
	}
}
