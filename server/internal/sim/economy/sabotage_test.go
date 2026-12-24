package economy

import (
	"bytes"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// sabotaged codes what [Economy.StateSabotage] does.
type sabotaged struct{ e *Economy }

func (s sabotaged) State(c *kernel.Coder) { s.e.StateSabotage(c) }

func (g *game) saveSabotage() []byte {
	g.Helper()
	loop, err := kernel.NewLoop([]byte(someSeed), sabotaged{g.e})
	if err != nil {
		g.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		g.Fatal(err)
	}
	return data
}

func TestSabotagedBuildingRests(t *testing.T) {
	g := newLab(t)
	g.withoutUpkeep()
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers = 3000
	p.buildings = []building{{kind: g.kind("fort")}, {kind: g.kind("grain_farm")}, {kind: g.kind("logging_camp")}, {kind: g.kind("port")}}
	if n := g.e.Working(capital); n != 3 {
		t.Fatalf("%d buildings can be stopped, want all but the fort", n)
	}
	revision := g.e.Revision()
	g.e.Sabotage(capital, 0, 600)
	if g.e.Revision() == revision || g.e.Working(capital) != 2 {
		t.Error("nothing was stopped")
	}
	rests := func(at int) bool {
		b := g.report(nation, capital).Buildings[at]
		return b.Limit == Sabotaged && !b.New && b.Level == 0 && b.Made == nil
	}
	if !rests(1) || rests(2) || rests(3) {
		t.Error("the report does not say at once which building rests")
	}

	for g.tick < 900 {
		before := g.has(nation, "grain")
		timber := g.has(nation, "timber")
		g.run()
		if idle := g.tick <= 600; rests(1) != idle || (g.has(nation, "grain") == before) != idle {
			t.Errorf("tick %d: the farm rests: %t, want %t", g.tick, rests(1), idle)
		}
		// The people of the farm have time for the camp, which otherwise makes at most 2000.
		if g.tick <= 600 && g.has(nation, "timber")-timber <= 2000 {
			t.Errorf("tick %d: the camp made %d", g.tick, g.has(nation, "timber")-timber)
		}
		g.check()
	}
	if g.e.Working(capital) != 3 || g.e.Working(0) != 0 {
		t.Error("the building is not repaired, or a missing province has some")
	}

	// The list stays in order whichever comes first.
	g.e.Sabotage(capital, 2, 1200)
	g.e.Sabotage(capital, 0, 1500)
	g.check()
	if len(p.broken) != 2 || p.broken[0] != (broken{1, 1500}) || p.broken[1] != (broken{3, 1200}) {
		t.Errorf("broken = %v", p.broken)
	}
}

func TestSabotageCutsTheRoad(t *testing.T) {
	c := newChain(t)
	if made := c.made(); made[1] == 0 || made[2] == 0 {
		t.Fatalf("made %v before", made)
	}
	at := -1
	for i, position := range c.e.working(c.e.province(c.near)) {
		if c.e.province(c.near).buildings[position].kind == c.kind("road") {
			at = i
		}
	}
	c.e.Sabotage(c.near, at, 300)
	if made := c.made(); made[0] == 0 || made[1] != 0 || made[2] != 0 || made[3] == 0 {
		t.Errorf("made %v without the road", made)
	}
	c.e.repair(301)
	if made := c.made(); made[1] == 0 || made[2] == 0 {
		t.Errorf("made %v after the repair", made)
	}
}

func TestSabotagedPort(t *testing.T) {
	g := newGame(t, someSeed)
	capacity := func(nation int) kernel.Quantity {
		g.produce()
		return g.e.nations[nation].transport.Sea
	}
	for i := range g.e.nations {
		before := capacity(i)
		if before == 0 {
			continue
		}
		for p := range g.w.Provinces() {
			if p.Owner != g.e.nations[i].id {
				continue
			}
			own := g.e.province(p.ID)
			for n, at := range g.e.working(own) {
				if own.buildings[at].kind == g.kind("port") {
					g.e.Sabotage(p.ID, n, 1)
					break
				}
			}
		}
		if after := capacity(i); after >= before {
			t.Errorf("%d can be carried by sea without ports, and %d with them", after, before)
		}
		return
	}
	t.Fatal("no nation uses the sea")
}

func TestSavedSabotage(t *testing.T) {
	g := newGame(t, someSeed)
	_, capital := g.home("ming_china")
	g.e.Sabotage(capital, 1, 900)
	data := g.saveSabotage()
	other := newGame(t, someSeed)
	if _, err := kernel.DecodeState(data, sabotaged{other.e}); err != nil {
		t.Fatal(err)
	}
	other.check()
	if !bytes.Equal(other.saveSabotage(), data) || other.e.Working(capital) != g.e.Working(capital) {
		t.Error("the sabotage differs")
	}
	p := g.e.province(capital)
	for name, list := range map[string][]broken{
		"no such building": {{at: 99, last: 300}},
		"twice":            {{at: 0, last: 300}, {at: 0, last: 600}},
		"no end":           {{at: 0}},
	} {
		p.broken = list
		if g.e.Validate(g.w, g.l) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
