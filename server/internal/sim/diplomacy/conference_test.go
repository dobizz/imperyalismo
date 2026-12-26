package diplomacy

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// summit is a match of six nations in which those from 2 on are at war with nation 1.
type summit struct {
	*testing.T
	w      *world.World
	wars   *Wars
	x      *Conferences
	broke  []world.NationID
	enemys []world.ProvinceID // The provinces of nation 1, the capital first.
}

const opens = 12 * hour

func newSummit(t *testing.T, points map[world.NationID]int64) *summit {
	t.Helper()
	set, err := gameContent()
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.New(set, []string{"austria", "denmark", "england", "france", "portugal", "venice"})
	if err != nil {
		t.Fatal(err)
	}
	x := &summit{T: t, w: w}
	if x.wars, err = NewWars(w); err != nil {
		t.Fatal(err)
	}
	if x.x, err = NewConferences(set); err != nil {
		t.Fatal(err)
	}
	x.enemys = provincesOf(w, 1)
	for n := world.NationID(2); n <= 6; n++ {
		if p, ok := points[n]; ok {
			startWar(t, x.wars, n, 1)
			x.score(n, p)
		}
	}
	return x
}

// score sets the balance of a nation against nation 1.
func (x *summit) score(n world.NationID, balance int64) {
	x.wars.scores = slices.DeleteFunc(x.wars.scores, func(s score) bool { return s.nation == n || s.enemy == n })
	if balance > 0 {
		x.wars.scores = append(x.wars.scores, score{n, 1, balance})
	} else if balance < 0 {
		x.wars.scores = append(x.wars.scores, score{1, n, -balance})
	}
	slices.SortFunc(x.wars.scores, compareScores)
}

func (x *summit) bankrupt(n world.NationID) bool { return slices.Contains(x.broke, n) }

func (x *summit) open(n world.NationID) {
	x.Helper()
	if err := x.x.Open(opens, x.wars, n, 1); err != nil {
		x.Fatal(err)
	}
}

func (x *summit) demand(tick kernel.Tick, n world.NationID, money kernel.Quantity, provinces ...world.ProvinceID) error {
	return x.x.Demand(tick, x.w, x.wars, n, 1, Demands{provinces, money})
}

func (x *summit) must(err error) {
	x.Helper()
	if err != nil {
		x.Fatal(err)
	}
}

func (x *summit) update(tick kernel.Tick) { x.x.Update(tick, x.w, x.wars, x.bankrupt) }

func (x *summit) agreed(tick, revision kernel.Tick) (Settlement, error) {
	return x.x.Agreed(tick, x.w, x.wars, x.bankrupt, 1, revision)
}

// revision returns the one that nation 1 sees.
func (x *summit) revision() kernel.Tick { return x.x.Sheets(x.w, x.wars, 1)[0].Revision }

func wantAwards(t *testing.T, got Settlement, want ...Award) {
	t.Helper()
	if got.Enemy != 1 || !reflect.DeepEqual(got.Awards, want) {
		t.Errorf("awards = %+v, want %+v", got.Awards, want)
	}
}

func award(n world.NationID, money kernel.Quantity, provinces ...world.ProvinceID) Award {
	return Award{n, Demands{provinces, money}}
}

func TestNewConferencesNeedsBalance(t *testing.T) {
	if _, err := NewConferences(worldtest.Content()); !errors.Is(err, ErrBalance) {
		t.Errorf("err = %v", err)
	}
}

func TestOpen(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 10, 3: 9})
	if from := x.x.OpenFrom(x.wars, 2, 1); from != 12*hour {
		t.Errorf("from tick %d", from)
	}
	if x.x.OpenFrom(x.wars, 4, 1) != 0 {
		t.Error("open in peace")
	}
	for name, tt := range map[string]struct {
		tick          kernel.Tick
		nation, enemy world.NationID
	}{
		"too early":      {opens - 1, 2, 1},
		"without a war":  {opens, 4, 1},
		"lacks a point":  {opens, 3, 1},
		"loses the war":  {opens, 1, 2},
		"no such nation": {opens, 2, 0},
	} {
		if err := x.x.Open(tt.tick, x.wars, tt.nation, tt.enemy); !errors.Is(err, ErrConference) {
			t.Errorf("%s: %v", name, err)
		}
	}
	x.open(2)
	x.score(3, 50)
	if err := x.x.Open(opens, x.wars, 3, 1); !errors.Is(err, ErrConference) {
		t.Errorf("a second one: %v", err)
	}
}

// Demands beyond the contribution are rejected.
func TestDemandsCost(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 60, 3: 30, 4: 0, 5: -5})
	capital, a, b, c := x.enemys[0], x.enemys[1], x.enemys[2], x.enemys[3]
	if err := x.demand(opens, 2, 0, a); !errors.Is(err, ErrNoConference) {
		t.Errorf("without a conference: %v", err)
	}
	x.open(2)
	for name, tt := range map[string]struct {
		nation    world.NationID
		money     kernel.Quantity
		provinces []world.ProvinceID
		want      error
	}{
		"nothing":               {2, 0, nil, nil},
		"three provinces":       {2, 0, []world.ProvinceID{a, b, c}, nil},
		"the capital":           {2, 0, []world.ProvinceID{capital}, nil},
		"one more":              {2, 0, []world.ProvinceID{capital, a}, ErrDemands},
		"a coin more":           {2, 1, []world.ProvinceID{a, b, c}, ErrDemands},
		"money":                 {2, 6_000_000, nil, nil},
		"more money":            {2, 6_000_001, nil, ErrDemands},
		"all the money":         {2, 1<<63 - 1, nil, ErrDemands},
		"debt":                  {2, -1, nil, ErrTerms},
		"twice the same":        {2, 0, []world.ProvinceID{a, a}, ErrTerms},
		"too many":              {2, 0, make([]world.ProvinceID, 11), ErrTerms},
		"who has just joined":   {3, 1_000_000, []world.ProvinceID{a}, nil},
		"beyond its own":        {3, 1_000_001, []world.ProvinceID{a}, ErrDemands},
		"who has done nothing":  {4, 0, nil, ErrConference},
		"who loses":             {5, 0, nil, ErrConference},
		"who is at peace":       {6, 0, nil, ErrNoConference},
		"the nation itself too": {1, 0, nil, ErrNoConference},
	} {
		if err := x.demand(opens, tt.nation, tt.money, tt.provinces...); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
	// Half for what one occupies or owned at the start.
	occupy(t, x.w, capital, 2, 5)
	x.must(x.x.Demand(opens, x.w, x.wars, 2, 1, Demands{Provinces: []world.ProvinceID{capital, a}}))
	x.wars.homelands = append(x.wars.homelands, homeland{2, a})
	x.must(x.demand(opens, 2, 2_000_000, capital, a))
	if got := x.x.Cost(x.w, x.wars, 3, 1, a); got != 20 {
		t.Errorf("for another it costs %d", got)
	}
	// Who opened it stays, whatever its balance is now, but can demand nothing.
	x.score(2, -3)
	x.must(x.demand(opens, 2, 0))
	if err := x.demand(opens, 2, 1); !errors.Is(err, ErrDemands) {
		t.Errorf("without a balance: %v", err)
	}
}

// A province goes to who occupies it, then by the balance, then by the order in the match. What is lost costs nothing.
func TestOneProvinceAndSeveralDemands(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 40, 3: 40, 4: 60})
	a, b, c := x.enemys[1], x.enemys[2], x.enemys[3]
	x.open(2)
	x.must(x.demand(opens, 2, 0, a, b))
	x.must(x.demand(opens, 3, 0, b, a))
	x.update(opens)
	got, err := x.agreed(opens+1, x.revision())
	x.must(err)
	wantAwards(t, got, award(2, 0, a, b), award(3, 0))
	x.must(x.demand(opens+1, 4, 0, a, c))
	occupy(t, x.w, b, 3, opens)
	x.update(opens + 1)
	got, err = x.agreed(opens+2, x.revision())
	x.must(err)
	wantAwards(t, got, award(2, 0), award(3, 0, b), award(4, 0, a, c))

	// What everybody is told. Only the nation that it is on gets the revision, and what silence means.
	for _, n := range []world.NationID{1, 2, 5} {
		sheets := x.x.Sheets(x.w, x.wars, n)
		if n == 5 {
			if len(sheets) != 0 {
				t.Error("a nation at peace is told")
			}
			continue
		}
		s := sheets[0]
		p := s.Parties[1]
		if len(sheets) != 1 || s.Enemy != 1 || s.End != opens+24*hour || len(s.Parties) != 3 || p.Nation != 3 ||
			p.Provinces[0] != (SheetProvince{b, 10, true, n == 1}) || p.Provinces[1] != (SheetProvince{a, 20, false, false}) ||
			(s.Revision != 0) != (n == 1) {
			t.Errorf("nation %d is told %+v", n, s)
		}
	}
}

// If the balance has fallen, demands are dropped from the last one on, and a province may go to another then.
func TestDemandsThatNoLongerFit(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 60, 3: 20})
	a, b := x.enemys[1], x.enemys[2]
	x.open(2)
	x.must(x.demand(opens, 2, 2_000_000, a, b))
	x.must(x.demand(opens, 3, 0, b))
	x.update(opens)
	revision := x.revision()
	x.update(opens + 1)
	if x.revision() != revision {
		t.Error("nothing changed but the revision")
	}
	for balance, want := range map[int64][]Award{
		59:  {award(2, 0, a, b), award(3, 0)},
		39:  {award(2, 0, a), award(3, 0, b)},
		19:  {award(2, 0), award(3, 0, b)},
		-10: {award(2, 0), award(3, 0, b)},
	} {
		x.score(2, balance)
		if _, err := x.agreed(opens+2, revision); !errors.Is(err, ErrNoConference) {
			t.Errorf("balance %d: the old revision: %v", balance, err)
		}
		x.update(opens + 2)
		got, err := x.agreed(opens+3, x.revision())
		x.must(err)
		wantAwards(t, got, want...)
		x.score(2, 60)
		x.update(opens + 1)
	}
}

// The enemy keeps a province: the last one of who has achieved the least. A province that it no longer has is no
// demand, but the others are not told.
func TestTheEnemyKeepsOneProvince(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 100, 3: 60})
	for _, id := range x.enemys[4:] {
		x.must(x.w.SetOwner(id, 0))
	}
	capital, a, b, c := x.enemys[0], x.enemys[1], x.enemys[2], x.enemys[3]
	x.open(2)
	x.must(x.demand(opens, 2, 1_000_000, capital, a))
	x.must(x.demand(opens, 3, 1_000_000, b, c))
	x.update(opens)
	got, err := x.agreed(opens, x.revision())
	x.must(err)
	wantAwards(t, got, award(2, 1_000_000, capital, a), award(3, 1_000_000, b))
	shown := func(n world.NationID) (list []bool) {
		for _, p := range x.x.Sheets(x.w, x.wars, n)[0].Parties {
			for _, d := range p.Provinces {
				list = append(list, d.Granted)
			}
			if !p.Money.Granted {
				t.Error("no money")
			}
		}
		return list
	}
	if got := shown(1); !slices.Equal(got, []bool{true, true, true, false}) {
		t.Errorf("the enemy is told %v", got)
	}
	x.must(x.w.SetOwner(a, 5))
	x.update(opens + 1)
	for n, want := range map[world.NationID][]bool{1: {true, false, true, false}, 2: {true, true, true, true}} {
		if got := shown(n); !slices.Equal(got, want) {
			t.Errorf("nation %d is told %v, want %v", n, got, want)
		}
	}
}

// Silence gives each what it demands and occupies, and nothing else.
func TestSilence(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 60, 3: 30, 4: 30})
	a, b, c := x.enemys[1], x.enemys[2], x.enemys[3]
	x.open(2)
	occupy(t, x.w, a, 2, 5)
	occupy(t, x.w, b, 4, 5)
	occupy(t, x.w, c, 3, 5)
	x.must(x.demand(opens, 2, 1_000_000, a, b))
	x.must(x.demand(opens, 3, 0, b))
	x.update(opens)
	end := opens + 24*hour
	if _, ok := x.x.Due(end-1, x.w, x.wars, x.bankrupt); ok {
		t.Fatal("too early")
	}
	got, ok := x.x.Due(end, x.w, x.wars, x.bankrupt)
	if !ok {
		t.Fatal("no end")
	}
	wantAwards(t, got, award(2, 0, a), award(3, 0))
	if _, ok := x.x.Due(end, x.w, x.wars, x.bankrupt); ok || len(x.x.Sheets(x.w, x.wars, 1)) != 0 {
		t.Error("it goes on")
	}
}

// Who has peace or is bankrupt is out. If nobody is left, the conference lapses.
func TestPartiesLeave(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 40, 3: 20})
	a := x.enemys[1]
	x.open(2)
	x.must(x.demand(opens, 2, 0, a))
	x.must(x.demand(opens, 3, 0, a))
	x.update(opens)
	revision := x.revision()
	x.must(x.wars.End(opens+1, 1, 2))
	if _, err := x.agreed(opens+1, revision); !errors.Is(err, ErrNoConference) {
		t.Errorf("accepted what had changed in the same tick: %v", err)
	}
	x.update(opens + 1)
	got, err := x.agreed(opens+2, x.revision())
	x.must(err)
	wantAwards(t, got, award(3, 0, a))
	x.broke = []world.NationID{3}
	if _, err := x.agreed(opens+2, x.revision()); !errors.Is(err, ErrNoConference) {
		t.Errorf("accepted from nobody: %v", err)
	}
	if _, ok := x.x.Due(opens+24*hour, x.w, x.wars, x.bankrupt); ok {
		t.Error("peace with nobody")
	}

	y := newSummit(t, map[world.NationID]int64{2: 40})
	y.open(2)
	y.broke = []world.NationID{2}
	revised := y.x.Revision()
	y.update(opens)
	if len(y.x.list) != 0 || y.x.Revision() == revised {
		t.Error("it did not lapse")
	}
	y.update(opens)
	if y.x.Revision() != revised+1 {
		t.Error("vision looks again though there is nothing")
	}
	if _, err := y.agreed(opens, 1); !errors.Is(err, ErrNoConference) {
		t.Errorf("accepted: %v", err)
	}
}

func TestRefuse(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 40, 3: 40})
	if err := x.x.Close(opens, 1, true); !errors.Is(err, ErrNoConference) {
		t.Errorf("refused nothing: %v", err)
	}
	x.open(2)
	x.must(x.x.Close(opens+5, 1, true))
	if err := x.x.Open(opens+5+24*hour-1, x.wars, 3, 1); !errors.Is(err, ErrConference) {
		t.Errorf("too early: %v", err)
	}
	if from := x.x.OpenFrom(x.wars, 3, 1); from != opens+5+24*hour {
		t.Errorf("open from %d", from)
	}
	// If the pause has not been forgotten yet, it starts anew.
	x.must(x.x.Open(opens+5+24*hour, x.wars, 3, 1))
	x.must(x.x.Close(3*opens+6, 1, true))
	if len(x.x.refusals) != 1 {
		t.Errorf("refusals = %v", x.x.refusals)
	}
	x.update(3*opens + 6 + 24*hour - 1)
	if len(x.x.refusals) != 1 {
		t.Error("forgotten too early")
	}
	x.update(3*opens + 6 + 24*hour)
	if len(x.x.refusals) != 0 {
		t.Error("not forgotten")
	}
}

// In any conference no province goes to two, nobody gets more than it paid for, the enemy keeps something, and silence gives no more than what is occupied.
func TestJudgeIsFair(t *testing.T) {
	rng := rand.New(rand.NewPCG(6, 8)) //nolint:gosec // A test.
	dropped, cut, contested := 0, 0, 0
	for range 3000 {
		points := map[world.NationID]int64{}
		for n := world.NationID(2); n <= 6; n++ {
			if rng.IntN(4) > 0 {
				points[n] = 1 + rng.Int64N(100)
			}
		}
		points[2] = 10 + rng.Int64N(91)
		x := newSummit(t, points)
		have := x.enemys[:1+rng.IntN(len(x.enemys))]
		for _, id := range x.enemys[len(have):] {
			x.must(x.w.SetOwner(id, 0))
		}
		for _, id := range have {
			if n := world.NationID(rng.IntN(12)); points[n] > 0 { //nolint:gosec // Small.
				occupy(t, x.w, id, n, 1)
			}
		}
		x.open(2)
		for n := world.NationID(2); n <= 6; n++ {
			for range 4 { // The most of four tries.
				list := slices.Clone(x.enemys)
				rng.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
				_ = x.demand(opens, n, kernel.Quantity(rng.IntN(3)*700_000), list[:rng.IntN(min(len(list), 6))]...)
			}
		}
		for n := range points {
			if rng.IntN(3) == 0 {
				x.score(n, points[n]-rng.Int64N(60))
			}
		}
		x.update(opens)
		c := &x.x.list[0]
		for _, how := range []outcome{asShown, ifAgreed, ifSilent} {
			won := x.x.judge(x.w, x.wars, c, how)
			owner, taken := map[world.ProvinceID]world.NationID{}, 0
			for i, p := range c.parties {
				if cost := x.x.costOf(x.w, x.wars, c, i, won[i]); cost > max(0, x.wars.Balance(p.nation, 1)) {
					t.Fatalf("nation %d gets %d points", p.nation, cost)
				}
				for j, id := range p.demands.Provinces {
					at, _ := x.w.Province(id)
					if won[i]&(1<<j) == 0 {
						if at.Owner == 1 {
							dropped++
						}
						continue
					}
					taken++
					if owner[id] != 0 {
						t.Fatalf("province %d goes to %d and %d", id, owner[id], p.nation)
					}
					owner[id] = p.nation
					if how != asShown && at.Owner != 1 || how == ifSilent && at.Occupier != p.nation {
						t.Fatalf("outcome %d gives %+v to %d", how, at, p.nation)
					}
				}
				if how == ifSilent && won[i]&moneyBit != 0 {
					t.Fatal("money for silence")
				}
			}
			if how != asShown && taken >= len(have) {
				t.Fatal("the enemy has nothing left")
			}
			if taken == len(have)-1 {
				cut++
			}
			for i, p := range c.parties {
				for j, id := range p.demands.Provinces {
					if won[i]&(1<<j) == 0 && owner[id] != 0 {
						contested++
					}
				}
			}
		}
	}
	if min(dropped, cut, contested) < 100 {
		t.Errorf("only %d dropped, %d cut and %d contested", dropped, cut, contested)
	}
}

type savedConferences struct{ *Conferences }

func TestConferencesAreSaved(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 60, 3: 40})
	x.open(2)
	x.must(x.demand(opens, 2, 1_000_000, x.enemys[1], x.enemys[2]))
	x.must(x.demand(opens, 3, 0, x.enemys[1]))
	x.update(opens)
	x.x.refusals = []refusal{{3, 70}, {4, 80}}
	encode := func(y *Conferences) []byte {
		loop, err := kernel.NewLoop([]byte("sixteen byte seed"), savedConferences{y})
		x.must(err)
		data, err := kernel.EncodeState(loop)
		x.must(err)
		return data
	}
	read := func(data []byte) *Conferences {
		y, err := NewConferences(x.w.Content())
		x.must(err)
		_, err = kernel.DecodeState(data, savedConferences{y})
		x.must(err)
		return y
	}
	y := read(encode(x.x))
	x.must(y.Validate(x.w, x.wars))
	if string(encode(y)) != string(encode(x.x)) || !reflect.DeepEqual(y.Sheets(x.w, x.wars, 1), x.x.Sheets(x.w, x.wars, 1)) {
		t.Error("the conferences differ")
	}
	rules := []string{
		"Conferences.war", "Conferences.length", "Conferences.pause", "Conferences.least", "Conferences.provinces",
		"Conferences.province", "Conferences.capital", "Conferences.share", "Conferences.ducats", "Conferences.revision",
		"Conferences.claim", "Conferences.recognised", // The Congress has the state of the latter.
	}
	for _, path := range kerneltest.Unencoded(x.x, func() []byte { return encode(x.x) }, rules...) {
		t.Errorf("%s is not encoded", path)
	}
	for name, damage := range map[string]func(*Conferences){
		"on nobody":             func(y *Conferences) { y.list[0].enemy = 0 },
		"that ends at once":     func(y *Conferences) { y.list[0].end = 0 },
		"with nobody":           func(y *Conferences) { y.list[0].parties = nil },
		"with a friend":         func(y *Conferences) { y.list[0].parties[1].nation = 5 },
		"out of order":          func(y *Conferences) { slices.Reverse(y.list[0].parties) },
		"debt":                  func(y *Conferences) { y.list[0].parties[0].demands.Money = -1 },
		"no province":           func(y *Conferences) { y.list[0].parties[0].demands.Provinces[0] = 9999 },
		"a province twice":      func(y *Conferences) { p := y.list[0].parties[0].demands.Provinces; p[1] = p[0] },
		"what nobody demands":   func(y *Conferences) { y.list[0].parties[1].shown |= moneyBit },
		"a refusal of nobody":   func(y *Conferences) { y.refusals[0].enemy = 0 },
		"refusals out of order": func(y *Conferences) { slices.Reverse(y.refusals) },
	} {
		y := read(encode(x.x))
		damage(y)
		if err := y.Validate(x.w, x.wars); !errors.Is(err, ErrConferences) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPayForPeace(t *testing.T) {
	b := newTable(t)
	settlement := Settlement{Enemy: alice, Awards: []Award{award(bruno, 600), award(clara, 401), award(4, 0)}}
	b.unchanged(ErrCannotPay, func() error { return b.PayForPeace(b.ledger, settlement) })
	settlement.Awards[1].Money = 400
	b.must(b.PayForPeace(b.ledger, settlement))
	b.wantHeld(alice, 0, 500)
	b.wantHeld(bruno, 1600, 500)
	b.wantHeld(clara, 1400, 500)
	b.must(b.ledger.Check())
}

func TestMakePeace(t *testing.T) {
	b := newTable(t)
	if err := b.MakePeace(5, b.ledger, b.relations, alice, alice); !errors.Is(err, ErrNation) {
		t.Errorf("with oneself: %v", err)
	}
	if err := b.MakePeace(5, b.ledger, b.relations, alice, bruno); !errors.Is(err, ErrAtPeace) {
		t.Errorf("without a war: %v", err)
	}
	wars := newWars(t)
	b.UseWars(wars)
	startWar(t, wars, alice, bruno)
	b.propose(1, bruno, alice, NewPeace(), &Payment{Payer: Proposer, Asset: economy.Money, Amount: 100})
	b.must(b.MakePeace(5, b.ledger, b.relations, alice, bruno))
	b.wantHeld(bruno, 1000, 500)
	if wars.AtWar(alice, bruno) || len(wars.Truces(alice, 6)) != 1 || len(b.Of(alice)) != 0 {
		t.Error("the war, or an offer to end it, is left")
	}
}
