package economy

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A building that a rule ordered starts only with its cost above the reserves, and one of the player with less.
func TestRuledBuildingKeepsTheReserves(t *testing.T) {
	g := newLab(t)
	g.withoutUpkeep()
	nation, capital := g.home("ming_china")
	reserve := kernel.Quantity(1)
	g.e.Keep(func(world.NationID, Asset) kernel.Quantity { return reserve })
	g.queue(nation, capital, "logging_camp", "")
	g.e.BindWork(capital)
	want := []Amount{{Money, 50_000}}
	b := g.e.Backlog(nation, capital)
	if b.Length != 1 || b.Paid || !b.Ruled || !slices.Equal(b.Cost, want) || !slices.Equal(g.e.Committed(g.w, nation), want) {
		t.Fatalf("%+v, committed %v", b, g.e.Committed(g.w, nation))
	}
	if other := g.e.Backlog(nation+1, capital); other.Length != 0 {
		t.Errorf("another nation has %+v", other)
	}
	g.give(nation, Money, 50_000)
	money := func() kernel.Quantity { return g.has(nation, Money) }
	work := func() WorkReport {
		r := g.e.Report(g.w, g.l, nation)
		at := slices.IndexFunc(r.Provinces, func(p ProvinceReport) bool { return p.ID == capital })
		return r.Provinces[at].Queue[0]
	}
	construct := func() {
		t.Helper()
		if err := g.e.construct(g.w, g.l); err != nil {
			t.Fatal(err)
		}
	}
	construct()
	if w := work(); money() != 50_000 || w.Wait != WaitForGoods || !slices.Equal(w.Missing, []Amount{{Money, 1}}) {
		t.Fatalf("money %d, %+v", money(), w)
	}
	reserve = 0
	if w := work(); w.Wait != NoWait {
		t.Errorf("%+v", w)
	}
	construct()
	if b := g.e.Backlog(nation, capital); money() != 0 || !b.Paid || g.e.Committed(g.w, nation) != nil {
		t.Errorf("money %d, %+v", money(), b)
	}
	// The player's own takes no notice.
	g.cancel(capital, 1)
	reserve = MaxTraining * kernel.One
	g.queue(nation, capital, "logging_camp", "")
	g.give(nation, Money, 50_000-money())
	if construct(); !g.e.Backlog(nation, capital).Paid || g.e.Backlog(nation, capital).Ruled {
		t.Error("the order of the player waits")
	}
}

func TestProspect(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.buildings = append(p.buildings[:0], building{kind: g.kind("road")}, building{kind: g.kind("road")})
	look := func(key string, good Asset, deposits ...world.Deposit) Prospect {
		return g.e.Prospect(nation, capital, key, good, deposits)
	}
	if r := look("road", ""); r.Have != 2 || !r.Possible || len(r.Cost) != 2 {
		t.Errorf("road %+v", r)
	}
	gold := world.Deposit{ID: 7, Good: "gold"}
	hidden := gold
	hidden.Hidden = true
	for name, c := range map[string]struct {
		got  Prospect
		want bool
	}{
		"no deposit":     {look("mine", "gold"), false},
		"deposit":        {look("mine", "gold", gold), true},
		"hidden":         {look("mine", "gold", hidden), false},
		"another good":   {look("mine", "tin", gold), false},
		"no such one":    {look("castle", ""), false},
		"no good named":  {look("mine", "", gold), false},
		"not a province": {g.e.Prospect(nation, 0, "road", "", nil), false},
		"not a nation":   {g.e.Prospect(0, capital, "road", "", nil), false},
	} {
		if c.got.Possible != c.want || c.got.Have != 0 {
			t.Errorf("%s: %+v", name, c.got)
		}
	}
	locked := slices.IndexFunc(g.e.nation(nation).rules.buildings, func(b buildingRule) bool { return b.locked && !b.extracts })
	if locked >= 0 && look(g.e.rules.buildings[locked].key, "").Possible {
		t.Error("possible without the technology")
	}
	// What the command allows and what this says are the same.
	deposits := map[world.ProvinceID][]world.Deposit{}
	for d := range g.w.Deposits() {
		at := g.w.Tile(d.Hex).Province
		deposits[at] = append(deposits[at], d)
	}
	found := map[bool]int{}
	for x := range g.w.Provinces() {
		if !g.w.IsPlayer(x.Owner) {
			continue
		}
		for _, rule := range g.e.rules.buildings {
			goods := []Asset{""}
			for _, o := range rule.options {
				if rule.extracts {
					goods = append(goods, o.outputs[0].asset)
				}
			}
			for _, good := range goods[min(1, len(goods)-1):] {
				can := g.e.Prospect(x.Owner, x.ID, rule.key, good, deposits[x.ID]).Possible
				if result := g.order(x.Owner, x.ID, rule.key, good); (result == kernel.Accepted) != can {
					t.Fatalf("%s for %q in province %d: %d, but possible is %t", rule.key, good, x.ID, result, can)
				} else if result == kernel.Accepted {
					queue := g.e.Queue(x.ID)
					g.cancel(x.ID, queue[len(queue)-1].ID)
				}
				found[can]++
			}
		}
	}
	if found[true] == 0 || found[false] == 0 {
		t.Errorf("found %v", found)
	}
	p.buildings = slices.Repeat(p.buildings[:1], 8)
	if r := look("road", ""); r.Possible || r.Have != 8 {
		t.Errorf("a full province: %+v", r)
	}
}
