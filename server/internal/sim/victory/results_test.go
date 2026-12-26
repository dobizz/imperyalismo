package victory

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func TestRank(t *testing.T) {
	t.Parallel()
	// Nation 1 has the best score, and so on.
	scores := func(ids ...world.NationID) (list []Score) {
		for _, id := range ids {
			list = append(list, Score{Nation: id, Economy: 900 - int64(id)})
		}
		return list
	}
	type place struct {
		nation world.NationID
		rank   int
		total  int64
	}
	for name, tt := range map[string]struct {
		scores []Score
		falls  []Fall
		want   []place
	}{
		"nobody":                    {nil, nil, nil},
		"only survivors":            {scores(3, 1, 2), nil, []place{{3, 1, 897}, {1, 2, 899}, {2, 3, 898}}},
		"the later the better":      {scores(4), []Fall{{1, Military, 5}, {2, Resigned, 9}}, []place{{4, 1, 896}, {2, 2, 0}, {1, 3, 0}}},
		"together in one tick":      {scores(5), []Fall{{4, Military, 5}, {1, Military, 9}, {2, Economic, 9}}, []place{{5, 1, 895}, {1, 2, 0}, {2, 2, 0}, {4, 4, 0}}},
		"two groups":                {scores(5, 6), []Fall{{1, Military, 5}, {2, Military, 5}, {3, Military, 6}, {4, Military, 6}}, []place{{5, 1, 895}, {6, 2, 894}, {3, 3, 0}, {4, 3, 0}, {1, 5, 0}, {2, 5, 0}}},
		"the only nation has lost":  {nil, []Fall{{1, Resigned, 5}}, []place{{1, 1, 0}}},
		"survivors with one score":  {[]Score{{Nation: 2, Economy: 5}, {Nation: 1, Economy: 5}}, nil, []place{{2, 1, 5}, {1, 2, 5}}},
		"nobody is left of several": {nil, []Fall{{1, Military, 5}, {2, Military, 5}}, []place{{1, 1, 0}, {2, 1, 0}}},
	} {
		before := slices.Clone(tt.falls)
		var got []place
		for _, p := range Rank(tt.scores, tt.falls) {
			if p.Score.Nation != p.Nation {
				t.Errorf("%s: nation %d has the score of %d", name, p.Nation, p.Score.Nation)
			}
			got = append(got, place{p.Nation, p.Rank, p.Score.Total()})
		}
		if !slices.Equal(got, tt.want) || !slices.Equal(tt.falls, before) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}

func TestTimeUp(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	r := Roll{falls: []Fall{{2, Resigned, 4}}}
	r.TimeUp(7, 1)
	if winner, over := r.Over(); winner != 1 || !over || r.End() != 7 || r.Validate(w) != nil {
		t.Errorf("winner %d, %t at %d, %v", winner, over, r.End(), r.Validate(w))
	}
	// Neither time nor a later loss changes the end.
	r.TimeUp(8, 3)
	falls := r.Judge(9, []Standing{has(1, 0), has(3, 1)})
	if winner, _ := r.Over(); winner != 1 || r.End() != 7 || len(falls) != 0 {
		t.Errorf("winner %d at %d, falls %v", winner, r.End(), falls)
	}
}

type archived struct{ *Archive }

func TestArchive(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	var land world.ProvinceID
	for p := range w.Provinces() {
		land = p.ID
	}
	claim := diplomacy.Resolution{Kind: diplomacy.ClaimResolution, Proposer: 1, Target: 2, Province: land}
	filled := func() *Archive {
		a := new(Archive)
		for day := range kernel.Tick(mostKept + 5) {
			a.Note((day+1)*Day, []Score{{Nation: 3, Economy: 1000, Diplomacy: 1000, Military: 1000}, {Nation: 1, Economy: 5}})
			a.Adopt(day+1, claim)
		}
		return a
	}
	a := filled()
	if days := a.Days(); len(days) != mostKept || days[0].Tick != 6*Day || !slices.Equal(days[0].Nations, []Total{{1, 5}, {3, 3000}}) {
		t.Errorf("%d days from %+v", len(days), days[0])
	}
	if list := a.Adopted(); len(list) != mostKept || list[0] != (Adoption{6, claim}) {
		t.Errorf("%d resolutions from %+v", len(list), list[0])
	}
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), archived{a})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	var again Archive
	if _, err := kernel.DecodeState(data, archived{&again}); err != nil || again.Validate(w) != nil {
		t.Fatal(err, again.Validate(w))
	}
	if !slices.Equal(again.adopted, a.adopted) || !slices.EqualFunc(again.days, a.days, func(x, y Totals) bool {
		return x.Tick == y.Tick && slices.Equal(x.Nations, y.Nations)
	}) {
		t.Error("the archive changed when it was saved")
	}

	for name, spoil := range map[string]func(*Archive){
		"too many days":             func(a *Archive) { a.days = append(a.days, Totals{Tick: 1000 * Day}) },
		"too many resolutions":      func(a *Archive) { a.adopted = append(a.adopted, Adoption{1000, claim}) },
		"within a day":              func(a *Archive) { a.days[0].Tick-- },
		"tick 0":                    func(a *Archive) { a.days[0].Tick = 0 },
		"days out of order":         func(a *Archive) { a.days[1].Tick = a.days[0].Tick },
		"a missing nation":          func(a *Archive) { a.days[0].Nations = []Total{{99, 1}} },
		"nations out of order":      func(a *Archive) { a.days[0].Nations = []Total{{2, 1}, {1, 1}} },
		"less than nothing":         func(a *Archive) { a.days[0].Nations = []Total{{1, -1}} },
		"more than everything":      func(a *Archive) { a.days[0].Nations = []Total{{1, 3001}} },
		"a resolution before":       func(a *Archive) { a.adopted[0].Tick = 0 },
		"resolutions out of order":  func(a *Archive) { a.adopted[1].Tick = a.adopted[0].Tick },
		"an unknown resolution":     func(a *Archive) { a.adopted[0].Kind = 9 },
		"a missing proposer":        func(a *Archive) { a.adopted[0].Proposer = 99 },
		"a missing target":          func(a *Archive) { a.adopted[0].Target = 0 },
		"a resolution about itself": func(a *Archive) { a.adopted[0].Target = 1 },
		"a claim to nothing":        func(a *Archive) { a.adopted[0].Province = 0 },
		"an embargo on a province":  func(a *Archive) { a.adopted[0].Kind = diplomacy.EmbargoResolution },
	} {
		a := filled()
		spoil(a)
		if a.Validate(w) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAdoptionsAreEvents(t *testing.T) {
	t.Parallel()
	seat := func(id world.NationID) kernel.Seat { return kernel.Seat(id + 4) } //nolint:gosec // Small.
	for kind, want := range map[diplomacy.ResolutionKind]EventKind{
		diplomacy.EmbargoResolution: Embargo, diplomacy.ClaimResolution: Claim, diplomacy.CondemnResolution: Condemnation,
	} {
		x := Adoption{8, diplomacy.Resolution{Kind: kind, Proposer: 1, Target: 2}}
		if got := x.Event(seat, "p"); got != (Event{8, want, 5, 6, "p"}) {
			t.Errorf("event %+v", got)
		}
	}
}
