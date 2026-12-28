package diplomacy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// warWorld has England, France and Venice as nations 1, 2 and 3.
func warWorld(t *testing.T) *world.World {
	t.Helper()
	set, err := gameContent()
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.New(set, []string{"england", "france", "venice"})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func newWars(t *testing.T) *Wars {
	t.Helper()
	x, err := NewWars(warWorld(t))
	if err != nil {
		t.Fatal(err)
	}
	return x
}

type savedWars struct{ *Wars }

func (s savedWars) bytes(t *testing.T) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), s.Wars)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNewWarsNeedsBalance(t *testing.T) {
	if _, err := NewWars(worldtest.New()); !errors.Is(err, ErrBalance) {
		t.Errorf("err = %v", err)
	}
}

func TestDeclareAndEnd(t *testing.T) {
	x := newWars(t)
	if x.TransferAfter() != 48*hour || x.Unrest() != 10 {
		t.Errorf("transfer %d, unrest %d", x.TransferAfter(), x.Unrest())
	}
	for name, tt := range map[string]struct{ a, b world.NationID }{
		"oneself": {alice, alice}, "nobody": {0, bruno}, "unknown": {alice, 200},
	} {
		if err := x.Declare(1, tt.a, tt.b, true); !errors.Is(err, ErrNation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if x.Any() || x.AtWar(alice, bruno) || x.AtWar(0, alice) || x.AtWar(200, alice) || x.AtWar(alice, 200) {
		t.Error("there is a war already")
	}
	if err := x.End(1, alice, bruno); !errors.Is(err, ErrAtPeace) {
		t.Errorf("end: %v", err)
	}
	revision := x.Revision()
	for _, pair := range [][2]world.NationID{{clara, bruno}, {bruno, alice}} {
		if err := x.Declare(5, pair[0], pair[1], false); err != nil {
			t.Fatal(err)
		}
	}
	if !x.Any() || !x.AtWar(alice, bruno) || !x.AtWar(bruno, clara) || x.AtWar(alice, clara) || x.Revision() == revision {
		t.Error("the wars are wrong")
	}
	if list := slices.Collect(x.All()); len(list) != 2 || list[0] != (War{Aggressor: bruno, Defender: alice, Since: 5}) {
		t.Errorf("wars: %v", list)
	}
	if err := x.MayDeclare(6, alice, bruno); !errors.Is(err, ErrAtWar) {
		t.Errorf("again: %v", err)
	}

	truce := kernel.Tick(48) * hour
	for _, other := range []world.NationID{alice, clara} {
		if err := x.End(10, bruno, other); err != nil {
			t.Fatal(err)
		}
	}
	if x.Any() || x.AtWar(alice, bruno) {
		t.Error("the war goes on")
	}
	if got := x.Truces(bruno, 11); !slices.Equal(got, []Truce{{alice, 10 + truce}, {clara, 10 + truce}}) {
		t.Errorf("truces of bruno: %v", got)
	}
	if got := x.Truces(clara, 11); !slices.Equal(got, []Truce{{bruno, 10 + truce}}) {
		t.Errorf("truces of clara: %v", got)
	}
	if err := x.MayDeclare(10+truce-1, alice, bruno); !errors.Is(err, ErrTruce) {
		t.Errorf("in the truce: %v", err)
	}
	revision = x.Revision()
	x.Prune(10 + truce - 1)
	if x.Revision() != revision || len(x.Truces(bruno, 11)) != 2 {
		t.Error("a truce is gone too soon")
	}
	// A declaration after the truce, and a second war's truce takes the place of the first.
	if err := x.Declare(10+truce, alice, bruno, true); err != nil {
		t.Fatal(err)
	}
	if len(x.Truces(alice, 11)) != 0 {
		t.Error("the old truce is kept")
	}
	x.Prune(10 + truce)
	if x.Revision() == revision || len(x.Truces(clara, 11)) != 0 {
		t.Error("the truce that is over is kept")
	}
}

func TestCauses(t *testing.T) {
	x := newWars(t)
	w := warWorld(t)
	homeOf := func(n world.NationID) world.ProvinceID {
		for p := range w.Provinces() {
			if p.Owner == n {
				return p.ID
			}
		}
		t.Fatal("no province")
		return 0
	}
	home, foreign := homeOf(alice), homeOf(bruno)
	owners := map[world.ProvinceID]world.NationID{}
	known := func(id world.ProvinceID) (world.NationID, bool) { n, ok := owners[id]; return n, ok }
	causes := func(tick kernel.Tick) uint64 { return x.Causes(tick, alice, known) }
	if causes(0) != 0 {
		t.Error("a cause out of nothing")
	}

	x.Wronged(5, bruno, alice)
	x.Wronged(9, bruno, alice) // The later one counts.
	x.Wronged(5, clara, bruno)
	week := kernel.Tick(168) * hour
	if causes(9+week-1) != 1<<bruno || causes(9+week) != 0 {
		t.Error("the grudge lasts the wrong time")
	}
	x.Prune(9 + week)
	if causes(10) != 0 {
		t.Error("the grudge is kept")
	}

	owners[home] = clara
	if causes(0) != 1<<clara {
		t.Error("no cause for a homeland")
	}
	owners[home] = alice
	if causes(0) != 0 {
		t.Error("a cause for what is one's own")
	}

	x.Conquered(alice, clara, foreign)
	x.Conquered(alice, bruno, foreign) // The later holder counts.
	x.Conquered(bruno, clara, home)
	for name, tt := range map[string]struct {
		owner world.NationID // 0 means unknown.
		want  uint64
	}{
		"unknown": {0, 1 << bruno}, "stale": {alice, 1 << bruno}, "holder": {bruno, 1 << bruno}, "another": {clara, 0},
	} {
		delete(owners, foreign)
		if tt.owner != 0 {
			owners[foreign] = tt.owner
		}
		if got := causes(0); got != tt.want {
			t.Errorf("%s: %b, want %b", name, got, tt.want)
		}
	}
	delete(owners, foreign)
	x.Regained(alice, foreign)
	x.Regained(alice, foreign) // There is none.
	if causes(0) != 0 {
		t.Error("the claim is kept")
	}
}

func TestClaims(t *testing.T) {
	x, w := newWars(t), warWorld(t)
	home, second, foreign := provincesOf(w, alice)[0], provincesOf(w, alice)[1], provincesOf(w, bruno)[0]
	x.Conquered(alice, bruno, foreign) // It was hers for a while.
	x.Conquered(clara, bruno, foreign) // The claim of another is not hers.
	for name, tt := range map[string]struct {
		owners map[world.ProvinceID]world.NationID // What she knows.
		want   []Claim
	}{
		"unknown":            {nil, []Claim{{foreign, bruno}}},
		"what she knew then": {map[world.ProvinceID]world.NationID{home: alice, second: alice, foreign: alice}, []Claim{{foreign, bruno}}},
		"held by the taker":  {map[world.ProvinceID]world.NationID{foreign: bruno}, []Claim{{foreign, bruno}}},
		"held by another":    {map[world.ProvinceID]world.NationID{foreign: clara}, nil},
		"homes, by province": {map[world.ProvinceID]world.NationID{home: clara, second: bruno, foreign: clara}, []Claim{{home, clara}, {second, bruno}}},
		"held by a minor":    {map[world.ProvinceID]world.NationID{home: minorOf(t, w), foreign: clara}, []Claim{{home, minorOf(t, w)}}},
	} {
		want := slices.Clone(tt.want)
		slices.SortFunc(want, func(a, b Claim) int { return int(a.Province) - int(b.Province) })
		got := x.Claims(alice, func(id world.ProvinceID) (world.NationID, bool) { n, ok := tt.owners[id]; return n, ok })
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	x.Regained(alice, foreign)
	if got := x.Claims(alice, func(world.ProvinceID) (world.NationID, bool) { return alice, true }); len(got) != 0 {
		t.Errorf("all is hers, and she claims %v", got)
	}
	x.Conquered(alice, bruno, foreign)
	// What is lost twice is one claim.
	x.Conquered(alice, bruno, home)
	if got := x.Claims(alice, func(id world.ProvinceID) (world.NationID, bool) { return bruno, id == home }); len(got) != 2 {
		t.Errorf("claims = %v", got)
	}
}

func minorOf(t *testing.T, w *world.World) world.NationID {
	t.Helper()
	for p := range w.Provinces() {
		if p.Owner != 0 && !w.WasSeated(p.Owner) {
			return p.Owner
		}
	}
	t.Fatal("no minor nation")
	return 0
}

func TestSavedWars(t *testing.T) {
	x := newWars(t)
	if err := x.Declare(3, alice, bruno, true); err != nil {
		t.Fatal(err)
	}
	if err := x.Declare(3, alice, clara, false); err != nil {
		t.Fatal(err)
	}
	if err := x.End(4, alice, clara); err != nil {
		t.Fatal(err)
	}
	x.Wronged(4, clara, alice)
	x.Conquered(bruno, alice, 7)
	read := newWars(t)
	data := savedWars{x}.bytes(t)
	if _, err := kernel.DecodeState(data, read); err != nil {
		t.Fatal(err)
	}
	if !read.AtWar(bruno, alice) || !slices.Equal((savedWars{read}).bytes(t), data) {
		t.Error("read otherwise")
	}

	for name, damage := range map[string]func(*Wars){
		"war with oneself":   func(x *Wars) { x.wars[0].Defender = x.wars[0].Aggressor },
		"war with nobody":    func(x *Wars) { x.wars[0].Defender = 200 },
		"war before time":    func(x *Wars) { x.wars[0].Since = -1 },
		"wars twice":         func(x *Wars) { x.wars = append(x.wars, x.wars[0]) },
		"truce in war":       func(x *Wars) { x.truces[0] = truce{alice, bruno, 9} },
		"truce backwards":    func(x *Wars) { x.truces[0].low, x.truces[0].high = clara, alice },
		"truces twice":       func(x *Wars) { x.truces = append(x.truces, x.truces[0]) },
		"wrong with oneself": func(x *Wars) { x.wrongs[0].offender = x.wrongs[0].victim },
		"wrongs twice":       func(x *Wars) { x.wrongs = append(x.wrongs, x.wrongs[0]) },
		"claim on nothing":   func(x *Wars) { x.claims[0].province = 0 },
		"claims twice":       func(x *Wars) { x.claims = append(x.claims, x.claims[0]) },
	} {
		bad := newWars(t)
		if _, err := kernel.DecodeState(data, bad); err != nil {
			t.Fatal(err)
		}
		damage(bad)
		if _, err := kernel.DecodeState((savedWars{bad}).bytes(t), newWars(t)); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// atWar gives the table wars between its three nations.
func (b *table) atWar() *Wars {
	b.Helper()
	x := newWars(b.T)
	b.UseWars(x)
	return x
}

func TestPeaceTreaty(t *testing.T) {
	b := newTable(t)
	// Before there are wars, nobody can make peace.
	b.unchanged(ErrAtPeace, func() error {
		_, err := b.Propose(0, b.ledger, alice, bruno, []Term{NewPeace()})
		return err
	})
	x := b.atWar()
	b.unchanged(ErrAtPeace, func() error {
		_, err := b.Propose(0, b.ledger, alice, bruno, []Term{NewPeace()})
		return err
	})
	b.must(x.Declare(0, alice, bruno, true))
	b.unchanged(ErrAtWar, func() error {
		_, err := b.Propose(1, b.ledger, alice, bruno, []Term{money(Proposer, 10, 0)})
		return err
	})
	if _, err := b.Propose(1, b.ledger, alice, bruno, []Term{NewPeace(), NewPeace()}); err == nil {
		t.Error("peace twice in one treaty")
	}
	number := b.propose(1, alice, bruno, NewPeace(), money(Proposer, 100, 0))
	b.propose(1, bruno, alice, NewPeace())
	b.must(b.Accept(2, b.ledger, b.relations, bruno, alice, number))
	if x.Any() {
		t.Error("the war goes on")
	}
	b.wantHeld(alice, 900, 500)
	b.wantHeld(bruno, 1100, 500) // What bruno set aside for the other proposal is back, too.
	if len(b.Of(bruno)) > 1 {
		t.Errorf("the other offer of peace is open: %v", b.Of(bruno))
	}
}

func TestDeclarationEndsTreaties(t *testing.T) {
	b := newTable(t)
	x := b.atWar()
	// Nothing to end.
	b.must(b.DeclareWar(0, b.ledger, b.relations, alice, bruno))
	for range 2 {
		number := b.propose(0, alice, bruno, money(Proposer, 100, 2))
		b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
	}
	b.propose(0, bruno, alice, money(Proposer, 50, 0))
	b.propose(0, alice, clara, money(Proposer, 20, 0))
	_, before := b.standing(alice, bruno)
	b.must(b.DeclareWar(1, b.ledger, b.relations, alice, bruno))
	if _, after := b.standing(alice, bruno); before-after != 20 {
		t.Errorf("reputation fell by %d, want once 20", before-after)
	}
	b.wantHeld(bruno, 1000, 500)
	b.wantHeld(alice, 980, 500) // Only the offer to clara is still set aside.
	b.must(b.ledger.Check())
	if len(b.Of(bruno)) != 0 || len(b.Of(clara)) != 1 {
		t.Errorf("treaties: %v and %v", b.Of(bruno), b.Of(clara))
	}
	if x.Causes(2, bruno, func(world.ProvinceID) (world.NationID, bool) { return 0, false }) != 1<<alice {
		t.Error("bruno has no cause")
	}
}

func TestDeclarationErrors(t *testing.T) {
	b := newTable(t)
	b.atWar()
	number := b.propose(0, alice, bruno, money(Proposer, 100, 2))
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
	other := newRelations(t, testRules(t, nil), alice, clara)
	if err := b.DeclareWar(1, b.ledger, other, alice, bruno); !errors.Is(err, ErrNation) {
		t.Errorf("unknown to the relations: %v", err)
	}
	// An empty ledger cannot give back what was set aside.
	set, err := gameContent()
	b.must(err)
	empty := economy.NewLedger(set)
	if err := b.DeclareWar(1, empty, b.relations, alice, bruno); err == nil {
		t.Error("an instalment treaty ended without its money")
	}
	b.propose(1, alice, bruno, money(Proposer, 100, 0))
	if err := b.DeclareWar(1, empty, b.relations, alice, bruno); err == nil {
		t.Error("an offer lapsed without its money")
	}
}

func TestBrokenTreatyGivesCause(t *testing.T) {
	b := newTable(t)
	x := b.atWar()
	number := b.propose(0, alice, bruno, money(Proposer, 100, 2))
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
	b.must(b.Break(1, b.ledger, b.relations, alice, bruno, number))
	if x.Causes(2, bruno, func(world.ProvinceID) (world.NationID, bool) { return 0, false }) != 1<<alice {
		t.Error("no cause")
	}
}
