package economy

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// What moving a capital costs in the content: 500 ducats and 12 hours.
const (
	moveMoney = 500_000
	moveTicks = 720
)

// mover is a lab with a nation that can pay for one move, its capital, and another of its provinces.
func mover(t *testing.T) (g *game, nation world.NationID, capital, to world.ProvinceID) {
	t.Helper()
	g = newLab(t)
	nation, capital = g.home("ming_china")
	g.give(nation, Money, moveMoney)
	return g, nation, capital, g.landOf(nation, capital)[0]
}

func (g *game) move(nation world.NationID, to world.ProvinceID) {
	g.Helper()
	if got := g.e.MoveCapital(g.w, nation, to); got != kernel.Accepted {
		g.Fatalf("the move is refused: %d", got)
	}
}

func (g *game) capital(nation world.NationID) world.ProvinceID {
	n, _ := g.w.Nation(nation)
	return n.Capital
}

func TestCapitalMoveCost(t *testing.T) {
	cost, ticks := CapitalMoveCost(realContent())
	if !slices.Equal(cost, []Amount{{Money, moveMoney}}) || ticks != moveTicks {
		t.Errorf("cost %v and %d ticks", cost, ticks)
	}
}

func TestCapitalMoveWaitsPaysOnceAndEnds(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	to := g.landOf(nation, capital)[0]
	before := g.e.Revision()
	g.move(nation, to)
	if g.e.MovingCapital(nation) != to || g.e.Revision() == before {
		t.Error("the move is not noted")
	}
	g.run()
	r := g.report(nation, to).Move
	if !r.Ordered || r.Wait != WaitForGoods || !slices.Equal(r.Missing, []Amount{{Money, moveMoney}}) || r.Done != 0 || r.Time != moveTicks {
		t.Errorf("a move that nobody can pay: %+v", r)
	}
	if _, ok := g.e.CapitalFund(nation); ok {
		t.Error("there is a fund before anything is paid")
	}

	g.give(nation, Money, 3*moveMoney) // So that a second charge would show.
	g.ticks(moveTicks - 1)
	if r = g.report(nation, to).Move; r.Wait != NoWait || r.Done != moveTicks-1 || r.Missing != nil {
		t.Errorf("a paid move: %+v", r)
	}
	if fund, ok := g.e.CapitalFund(nation); !ok || g.l.Balance(fund, Money) != moveMoney {
		t.Error("the cost is not set aside")
	}
	if g.capital(nation) != capital || g.has(nation, Money) != 2*moveMoney {
		t.Errorf("before the end the capital is %d, and %d money is left", g.capital(nation), g.has(nation, Money))
	}
	if g.report(nation, capital).Move.Ordered {
		t.Error("the old capital reports the move")
	}
	// The same order again changes and costs nothing.
	if got := g.e.MoveCapital(g.w, nation, to); got != kernel.InvalidTarget {
		t.Errorf("the same order again: %d", got)
	}
	g.check()
	g.run()
	if g.capital(nation) != to || g.e.MovingCapital(nation) != 0 || g.report(nation, to).Move.Ordered {
		t.Errorf("after the end the capital is %d", g.capital(nation))
	}
	g.ticks(5)
	if g.has(nation, Money) != 2*moveMoney {
		t.Errorf("%d money is left, want %d", g.has(nation, Money), 2*moveMoney)
	}
	g.check()
	// The old one can become the capital again, for the same cost.
	g.move(nation, capital)
	g.ticks(moveTicks)
	if g.capital(nation) != capital || g.has(nation, Money) != moveMoney {
		t.Error("the capital does not move back")
	}
}

func TestCapitalMoveIsRefused(t *testing.T) {
	g, nation, capital, to := mover(t)
	other, foreign := g.home("japan")
	occupied := g.landOf(nation, capital)[1]
	if err := g.w.Occupy(occupied, other, 1); err != nil {
		t.Fatal(err)
	}
	var free, sea world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Sea {
			sea = p.ID
		} else if p.Owner == 0 {
			free = p.ID
		}
	}
	for name, id := range map[string]world.ProvinceID{
		"foreign": foreign, "free": free, "sea": sea, "missing": 60000, "none": 0, "occupied": occupied, "the capital": capital,
	} {
		if got := g.e.MoveCapital(g.w, nation, id); got != kernel.InvalidTarget || g.e.MovingCapital(nation) != 0 {
			t.Errorf("%s: %d", name, got)
		}
	}
	if g.e.MoveCapital(g.w, 999, to) != kernel.InvalidTarget || g.e.MovingCapital(999) != 0 {
		t.Error("an unknown nation moves its capital")
	}
	if err := g.e.CancelCapitalMove(g.l, 999); err != nil {
		t.Error(err)
	}
	g.move(nation, to)
	if got := g.e.MoveCapital(g.w, nation, g.landOf(nation, capital)[2]); got != kernel.InvalidTarget || g.e.MovingCapital(nation) != to {
		t.Errorf("two moves at a time: %d", got)
	}
}

// However a move ends early, the part of the cost for the work not done comes back, once.
func TestCapitalMoveIsCancelled(t *testing.T) {
	for name, end := range map[string]func(g *game, nation, other world.NationID, to world.ProvinceID) error{
		"by its nation": func(g *game, nation, _ world.NationID, _ world.ProvinceID) error {
			return g.e.CancelCapitalMove(g.l, nation)
		},
		"by an occupation": func(g *game, _, other world.NationID, to world.ProvinceID) error {
			return errors.Join(g.w.Occupy(to, other, 1), g.e.DropLostMoves(g.w, g.l))
		},
		"by an occupation, seen by the economy": func(g *game, _, other world.NationID, to world.ProvinceID) error {
			return errors.Join(g.w.Occupy(to, other, 1), g.e.relocate(g.w, g.l))
		},
		"by a new owner": func(g *game, _, other world.NationID, to world.ProvinceID) error {
			return errors.Join(g.e.HandOver(g.l, to, other, 900), g.w.SetOwner(to, other))
		},
		"by a rebellion": func(g *game, _, _ world.NationID, to world.ProvinceID) error {
			return errors.Join(g.e.HandOver(g.l, to, 0, 900), g.w.SetOwner(to, 0))
		},
	} {
		for _, paid := range []bool{true, false} {
			g, nation, capital, to := mover(t)
			other, _ := g.home("japan")
			want := kernel.Quantity(moveMoney)
			g.move(nation, to)
			if paid {
				g.ticks(7)
				want = 495_138 // 713 of 720 ticks are not done: 495,138.8 rounded down.
			}
			before := g.e.Revision()
			if err := end(g, nation, other, to); err != nil {
				t.Fatal(err)
			}
			if g.has(nation, Money) != want || g.e.MovingCapital(nation) != 0 || g.e.Revision() == before {
				t.Errorf("%s: %d money, want %d", name, g.has(nation, Money), want)
			}
			if err := errors.Join(g.e.CancelCapitalMove(g.l, nation), g.e.DropLostMoves(g.w, g.l)); err != nil {
				t.Fatal(err)
			}
			g.ticks(moveTicks)
			if g.has(nation, Money) != want || g.capital(nation) != capital {
				t.Errorf("%s: later %d money and the capital %d", name, g.has(nation, Money), g.capital(nation))
			}
			g.check()
		}
	}
}

// What happens to other provinces does not concern a move, and a nation that lost its capital can make another one.
func TestCapitalMoveAfterTheOldOneIsLost(t *testing.T) {
	for name, lose := range map[string]func(g *game, capital world.ProvinceID, other world.NationID) error{
		"lost": func(g *game, capital world.ProvinceID, other world.NationID) error {
			return errors.Join(g.e.HandOver(g.l, capital, other, 900), g.w.SetOwner(capital, other))
		},
		"occupied": func(g *game, capital world.ProvinceID, other world.NationID) error {
			return g.w.Occupy(capital, other, 1)
		},
	} {
		for _, before := range []bool{true, false} {
			g, nation, capital, to := mover(t)
			other, theirs := g.home("japan")
			if before {
				if err := lose(g, capital, other); err != nil {
					t.Fatal(err)
				}
			}
			g.move(nation, to)
			g.ticks(3)
			if !before {
				if err := lose(g, capital, other); err != nil {
					t.Fatal(err)
				}
			}
			g.ticks(moveTicks - 3)
			if g.capital(nation) != to || g.capital(other) != theirs || g.e.links(g.w)[to-1] != ByCapital {
				t.Errorf("%s: the capital is %d", name, g.capital(nation))
			}
			// Winning the old one back does not make it the capital again.
			if name == "occupied" {
				if err := g.w.Occupy(capital, 0, 0); err != nil {
					t.Fatal(err)
				}
			}
			g.own(capital, nation)
			if g.run(); g.capital(nation) != to || g.e.links(g.w)[capital-1] == ByCapital {
				t.Errorf("%s: the old capital is one again", name)
			}
			g.check()
		}
	}
}

func TestCapitalMoveRestsWhileInsolvent(t *testing.T) {
	g, nation, _, to := mover(t)
	g.move(nation, to)
	g.run()
	g.e.nation(nation).insolventSince = 1
	if err := g.e.relocate(g.w, g.l); err != nil {
		t.Fatal(err)
	}
	if r := g.report(nation, to).Move; r.Wait != WaitForCredit || r.Done != 1 {
		t.Errorf("an insolvent nation: %+v", r)
	}
}

// contentWithCapital returns the content that ships with the game, but a nation starts with another capital.
func contentWithCapital(t *testing.T, from, to string) *content.Set {
	t.Helper()
	root, files, found := os.DirFS("../../../../content"), fstest.MapFS{}, 0
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, name)
		if strings.HasPrefix(name, "nations/") {
			line := []byte("\n  capital: " + from + "\n")
			found += bytes.Count(data, line)
			data = bytes.Replace(data, line, []byte("\n  capital: "+to+"\n"), 1)
		}
		files[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	set, err := content.Load(files)
	if err != nil || found != 1 {
		t.Fatalf("%d capitals changed: %v", found, err)
	}
	return set
}

// After a move everything that depends on the capital is as if it had always been the new one: connections, distances,
// administrative load and supply. The provinces between are where a mistake would show.
func TestConnectionsAndLoadAreThoseOfTheNewCapital(t *testing.T) {
	g := newGame(t, someSeed)
	nation, capital := g.home("ming_china")
	// The furthest province changes the most.
	to := g.landOf(nation, capital)[0]
	for _, id := range g.landOf(nation, capital) {
		if g.hexes(capital, id) > g.hexes(capital, to) {
			to = id
		}
	}
	links, loads := slices.Clone(g.e.links(g.w)), func() []Load { _, l := g.e.administration(g.w); return l }
	oldLoads := loads()
	g.e.nation(nation).move = relocation{to: to}
	g.give(nation, Money, 10*moveMoney)
	g.run()
	if !slices.Equal(g.e.links(g.w), links) {
		t.Error("the connections change before the move ends")
	}
	g.e.nation(nation).move.done = moveTicks - 1
	if err := g.e.relocate(g.w, g.l); err != nil {
		t.Fatal(err)
	}

	was, _ := g.w.Province(capital)
	is, _ := g.w.Province(to)
	var nations []string
	for n := range g.w.Nations() {
		if !n.Minor {
			nations = append(nations, n.Key)
		}
	}
	w, err := world.New(contentWithCapital(t, was.Key, is.Key), nations)
	if err != nil {
		t.Fatal(err)
	}
	always, err := New(w)
	if err != nil {
		t.Fatal(err)
	}
	// Its deposits lie elsewhere, which does not matter here, so nothing validates this.
	if _, err := kernel.DecodeState(g.save(), always); err != nil {
		t.Fatal(err)
	}
	if got, want := g.e.links(g.w), always.links(w); !slices.Equal(got, want) || slices.Equal(got, links) || got[to-1] != ByCapital {
		t.Errorf("connections %v, want %v", got, want)
	}
	_, want := always.administration(w)
	if got := loads(); !slices.Equal(got, want) || slices.Equal(got, oldLoads) || got[to-1].Distance != 0 || got[capital-1].Distance == 0 {
		t.Errorf("loads %v, want %v", got, want)
	}
	if got, want := g.e.Governance(g.w, nation), always.Governance(w, nation); got != want {
		t.Errorf("governance %+v, want %+v", got, want)
	}
	if got := g.e.SupplyBases(g.w); !slices.Equal(got, always.SupplyBases(w)) {
		t.Error("the bases of supply are others")
	}
	g.check()
}

type moveState struct{ e *Economy }

func (s moveState) State(c *kernel.Coder) { s.e.StateMoves(c) }

func TestSavedCapitalMoves(t *testing.T) {
	g, nation, capital, to := mover(t)
	g.move(nation, to)
	g.ticks(3)
	encode := func(e *Economy) []byte {
		loop, err := kernel.NewLoop([]byte(someSeed), moveState{e})
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	read, err := New(g.w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.DecodeState(encode(g.e), moveState{read}); err != nil {
		t.Fatal(err)
	}
	if got, want := read.nation(nation).move, (relocation{to: to, done: 3, escrow: 1}); got != want {
		t.Errorf("read %+v, want %+v", got, want)
	}

	var sea world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Sea {
			sea = p.ID
		}
	}
	n := g.e.nation(nation)
	saved := *n
	for name, damage := range map[string]func(){
		"work on nothing":    func() { n.move.to = 0 },
		"to the sea":         func() { n.move.to = sea },
		"to nowhere":         func() { n.move.to = 60000 },
		"of a fallen nation": func() { n.gone = true },
		"done":               func() { n.move.done = moveTicks },
		"less than none":     func() { n.move.done = -1 },
		"work without money": func() { n.move.escrow = 0 },
		"a future account":   func() { n.move.escrow = 99 },
		"another account":    func() { n.move.escrow, n.move.done = 0, 0 },
	} {
		damage()
		if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v", name, err)
		}
		*n = saved
	}
	g.check()
	// Two orders cannot share an account, and it must hold the cost.
	p := g.e.province(capital)
	p.builder, p.survey = nation, survey{ordered: true, escrow: 1}
	if err := g.e.Validate(g.w, g.l); err == nil {
		t.Error("a shared account: accepted")
	}
	p.builder, p.survey = 0, survey{}
	mustMove(t, g.l, Transfer{ConstructionAccount(1), Outside, Money, 1, Construction})
	if err := g.e.Validate(g.w, g.l); err == nil {
		t.Error("a part of the cost: accepted")
	}
}

func TestCapitalMoveReportsABrokenLedger(t *testing.T) {
	for name, act := range map[string]func(g *game, nation world.NationID, to world.ProvinceID) error{
		"finish": func(g *game, nation world.NationID, _ world.ProvinceID) error {
			g.e.nation(nation).move.done = moveTicks - 1
			return g.e.Run(g.w, g.l, 300)
		},
		"cancel": func(g *game, nation world.NationID, _ world.ProvinceID) error {
			return g.e.CancelCapitalMove(g.l, nation)
		},
		"lose": func(g *game, _ world.NationID, to world.ProvinceID) error {
			g.own(to, 0)
			return g.e.Run(g.w, g.l, 300)
		},
		"hand over": func(g *game, _ world.NationID, to world.ProvinceID) error { return g.e.HandOver(g.l, to, 0, 300) },
	} {
		g, nation, _, to := mover(t)
		g.move(nation, to)
		g.run()
		mustMove(t, g.l, Transfer{ConstructionAccount(1), Outside, Money, 1, Construction})
		if err := act(g, nation, to); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
