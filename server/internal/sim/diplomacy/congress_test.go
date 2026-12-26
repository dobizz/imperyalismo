package diplomacy

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// assembly is a Congress of six nations in a match of a week.
type assembly struct {
	*testing.T
	w         *world.World
	x         *Congress
	relations *Relations
	voters    []world.NationID
}

const (
	weekYear   = kernel.Tick(10_080)
	voteAt     = 10 * weekYear // The first vote begins, and ends.
	decideAt   = 25 * weekYear
	weekLength = 300 * weekYear
)

func newCongress(t *testing.T, w *world.World, days int64) *Congress {
	t.Helper()
	years, err := calendar.New(days)
	if err != nil {
		t.Fatal(err)
	}
	x, err := NewCongress(w.Content(), years)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func newAssembly(t *testing.T) *assembly {
	t.Helper()
	w := newSummit(t, nil).w
	a := &assembly{T: t, w: w, x: newCongress(t, w, 7), voters: []world.NationID{1, 2, 3, 4, 5, 6}}
	a.relations = newRelations(t, w.Content(), a.voters...)
	return a
}

func (a *assembly) must(err error) {
	a.Helper()
	if err != nil {
		a.Fatal(err)
	}
}

// trust sets the reputation of a nation.
func (a *assembly) trust(nation world.NationID, reputation int64) {
	i, _ := slices.BinarySearch(a.relations.nations, nation)
	a.relations.trust[i] = tally{{0, reputation - a.relations.reputation.start}}
}

// feel sets the relation of two nations.
func (a *assembly) feel(one, other world.NationID, relation int64) {
	i, _ := a.relations.pair(one, other)
	a.relations.pairs[i] = tally{{0, relation}}
}

func (a *assembly) run(tick kernel.Tick) { a.x.Run(tick, a.relations, a.voters) }

// vote brings a resolution of nation 1 against nation 2 to the first vote.
func (a *assembly) vote(kind ResolutionKind) Resolution {
	a.Helper()
	r := Resolution{Kind: kind, Proposer: 1, Target: 2}
	if kind == ClaimResolution {
		r.Province = provincesOf(a.w, 2)[0]
	}
	a.must(a.x.Propose(1, r))
	a.run(voteAt)
	if got, ok := a.x.Motion(); !ok || got != r {
		a.Fatalf("the vote is about %+v", got)
	}
	return r
}

func (a *assembly) cast(nation world.NationID, favour bool) {
	a.Helper()
	a.must(a.x.Cast(voteAt+1, 1, nation, favour))
}

func (a *assembly) verdict() Verdict {
	a.Helper()
	a.run(decideAt)
	o, ok := a.x.Last()
	if !ok {
		a.Fatal("there is no result")
	}
	return o.Verdict
}

// A nation has as many votes as reputation, and more votes for than against adopt a resolution.
func TestWeightsAndTies(t *testing.T) {
	for name, tt := range map[string]struct {
		reputations     [6]int64
		favour          []world.NationID // Besides 1. The others vote against, besides 2.
		votes, opposing int64
		want            Verdict
	}{
		"a majority by one":        {[6]int64{50, 50, 41, 40, 0, 0}, []world.NationID{3, 5}, 101, 100, Adopted},
		"a tie is not enough":      {[6]int64{50, 50, 40, 40, 0, 0}, []world.NationID{3, 5}, 100, 100, Rejected},
		"a minority by one":        {[6]int64{50, 51, 40, 40, 0, 0}, []world.NationID{3, 5}, 100, 101, Rejected},
		"fewer nations but heavy":  {[6]int64{100, 30, 30, 20, 10, 9}, nil, 100, 100, Rejected},
		"a tie of the least":       {[6]int64{0, 0, 1, 9, 10, 5}, []world.NationID{3, 4}, 30, 30, Rejected},
		"the least has ten":        {[6]int64{0, 10, 0, 0, 0, 10}, []world.NationID{3, 4, 5}, 40, 20, Adopted},
		"two beat four":            {[6]int64{100, 20, 90, 60, 60, 40}, []world.NationID{3}, 190, 180, Adopted},
		"the whole world but two":  {[6]int64{100, 100, 100, 100, 100, 100}, []world.NationID{3, 4, 5, 6}, 500, 100, Adopted},
		"nobody but the proposer":  {[6]int64{100, 10, 10, 10, 10, 10}, nil, 100, 50, Adopted},
		"nobody and no reputation": {[6]int64{10, 10, 10, 10, 10, 10}, nil, 10, 50, Rejected},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAssembly(t)
			a.vote(EmbargoResolution)
			for _, n := range a.voters[2:] {
				a.cast(n, !slices.Contains(tt.favour, n))
				a.cast(n, slices.Contains(tt.favour, n)) // The last word counts.
			}
			for i, r := range tt.reputations { // Those at the end count.
				a.trust(a.voters[i], r)
			}
			if got := a.verdict(); got != tt.want {
				t.Errorf("verdict %d, want %d", got, tt.want)
			}
			o, _ := a.x.Last()
			if favour, against := o.Tally(); favour != tt.votes || against != tt.opposing {
				t.Errorf("%d for and %d against, want %d and %d", favour, against, tt.votes, tt.opposing)
			}
			if wins := a.x.Wins(1); (wins == 1) != (tt.want == Adopted) || a.x.Wins(2) != 0 {
				t.Errorf("%d wins", wins)
			}
		})
	}
}

// Who says nothing votes by its relations: for if the proposer is dearer to it than the target.
func TestSilentNationsVote(t *testing.T) {
	a := newAssembly(t)
	if a.x.Silence(a.relations, 3) {
		t.Error("a voice without a vote")
	}
	a.vote(EmbargoResolution)
	a.feel(3, 1, 5)
	a.feel(3, 2, 4)
	a.feel(4, 1, 5)
	a.feel(4, 2, 5)
	a.feel(5, 1, -10)
	a.feel(5, 2, -9)
	a.feel(6, 1, -10)
	a.feel(6, 2, 40)
	a.cast(6, true) // What it says counts more.
	a.feel(1, 2, 50)
	a.verdict()
	o, _ := a.x.Last()
	want := []Vote{{1, 70, true}, {2, 70, false}, {3, 70, true}, {4, 70, false}, {5, 70, false}, {6, 70, true}}
	if !slices.Equal(o.Votes, want) {
		t.Errorf("votes = %+v, want %+v", o.Votes, want)
	}
	if o.Verdict != Rejected || o.Session != 1 || o.Tick != decideAt {
		t.Errorf("outcome = %+v", o)
	}
}

func TestResultTakesEffectNextTick(t *testing.T) {
	for _, kind := range []ResolutionKind{EmbargoResolution, ClaimResolution, CondemnResolution} {
		a := newAssembly(t)
		r := a.vote(kind)
		for _, n := range a.voters[2:] {
			a.cast(n, true)
		}
		a.run(decideAt - 1)
		if _, ok := a.x.Last(); ok {
			t.Fatal("decided too early")
		}
		if a.verdict() != Adopted {
			t.Fatal("not adopted")
		}
		inForce := func() bool {
			_, _, ok := a.x.InForce()
			if ok != (a.x.Embargoed(3, 2) || a.x.Recognised(1, r.Province)) {
				t.Error("what is in force has no effect")
			}
			return ok
		}
		if inForce() {
			t.Errorf("%d: in force in the tick of the vote", kind)
		}
		condemned, changed := a.x.Enforce(decideAt + 1)
		if !changed || (condemned == 2) != (kind == CondemnResolution) || inForce() == (kind == CondemnResolution) {
			t.Errorf("%d: condemned %d, changed %v", kind, condemned, changed)
		}
		for _, tick := range []kernel.Tick{decideAt + 2, 2 * decideAt} { // The next result is known, but not in effect.
			if condemned, changed := a.x.Enforce(tick); condemned != 0 || changed || inForce() == (kind == CondemnResolution) {
				t.Errorf("%d: condemned %d, changed %v at tick %d", kind, condemned, changed, tick)
			}
		}
		if _, changed := a.x.Enforce(2*decideAt + 1); changed == (kind == CondemnResolution) || inForce() {
			t.Errorf("%d: it lasts too long", kind)
		}
	}
}

func TestWhoIsBound(t *testing.T) {
	a := newAssembly(t)
	r := a.vote(EmbargoResolution)
	a.x.force, a.x.until = []Resolution{r}, 1_000_000
	for _, tt := range []struct {
		nation, partner world.NationID
		want            bool
	}{{1, 2, true}, {3, 2, true}, {2, 2, false}, {2, 3, false}, {3, 1, false}} {
		if got := a.x.Embargoed(tt.nation, tt.partner); got != tt.want {
			t.Errorf("Embargoed(%d, %d) = %v", tt.nation, tt.partner, got)
		}
	}
	province := provincesOf(a.w, 2)[0]
	a.x.force[0] = Resolution{Kind: ClaimResolution, Proposer: 1, Target: 2, Province: province}
	if a.x.Embargoed(1, 2) || !a.x.Recognised(1, province) || a.x.Recognised(2, province) || a.x.Recognised(1, province+1) {
		t.Error("the claim means something else")
	}
}

func TestSessions(t *testing.T) {
	w := newSummit(t, nil).w
	timed, endless := newCongress(t, w, 7), newCongress(t, w, 0)
	for _, tt := range []struct {
		x            *Congress
		tick         kernel.Tick
		number       int64
		vote, decide kernel.Tick
	}{
		{timed, 0, 1, voteAt, decideAt},
		{timed, 1, 1, voteAt, decideAt},
		{timed, decideAt, 1, voteAt, decideAt},
		{timed, decideAt + 1, 2, decideAt + voteAt, 2 * decideAt},
		{timed, 11 * decideAt, 11, 10*decideAt + voteAt, 11 * decideAt}, // In 1775.
		{timed, 11*decideAt + 1, 0, 0, 0},                               // It would decide when the match is over.
		{timed, 2 * weekLength, 0, 0, 0},
		{endless, 12 * 25 * 43_200, 12, (11*25 + 10) * 43_200, 12 * 25 * 43_200},
		{endless, 12*25*43_200 + 1, 13, (12*25 + 10) * 43_200, 13 * 25 * 43_200},
	} {
		number, vote, decide := tt.x.Session(tt.tick)
		if number != tt.number || vote != tt.vote || decide != tt.decide {
			t.Errorf("Session(%d) = %d, %d, %d, want %d, %d, %d", tt.tick, number, vote, decide, tt.number, tt.vote, tt.decide)
		}
	}
}

func TestProposing(t *testing.T) {
	a := newAssembly(t)
	r := Resolution{Kind: EmbargoResolution, Proposer: 3, Target: 2}
	if err := a.x.Withdraw(3); !errors.Is(err, ErrCongress) {
		t.Errorf("withdrawing nothing: %v", err)
	}
	a.must(a.x.Propose(1, r))
	r.Kind = CondemnResolution
	a.must(a.x.Propose(voteAt, r)) // In the last tick, in the place of the other.
	a.must(a.x.Propose(voteAt, Resolution{Kind: EmbargoResolution, Proposer: 1, Target: 2}))
	if got := a.x.Proposals(a.relations); len(got) != 2 || got[1] != r {
		t.Errorf("proposals = %+v", got)
	}
	a.must(a.x.Withdraw(1))
	for name, refused := range map[string]error{
		"on itself":        a.x.Propose(1, Resolution{Kind: EmbargoResolution, Proposer: 1, Target: 1}),
		"during a vote":    a.x.Propose(voteAt+1, r),
		"after the last":   a.x.Propose(11*decideAt+1, r),
		"no vote on yet":   a.x.Cast(voteAt, 1, 4, true),
		"withdrawn before": a.x.Withdraw(1),
	} {
		if !errors.Is(refused, ErrCongress) {
			t.Errorf("%s: %v", name, refused)
		}
	}
	before := a.x.Revision()
	a.run(voteAt - 1)
	if _, ok := a.x.Motion(); ok || a.x.Revision() != before {
		t.Error("the vote began too early")
	}
	a.run(voteAt)
	for name, refused := range map[string]error{
		"the proposer":  a.x.Cast(voteAt+1, 1, 3, false),
		"the target":    a.x.Cast(voteAt+1, 1, 2, true),
		"another":       a.x.Cast(voteAt+1, 2, 1, true),
		"a later one":   a.x.Cast(decideAt+1, 1, 1, true),
		"nothing there": a.x.Withdraw(3),
	} {
		if !errors.Is(refused, ErrCongress) {
			t.Errorf("%s: %v", name, refused)
		}
	}
	a.must(a.x.Cast(decideAt, 1, 1, true)) // In the last tick.
	if favour, cast := a.x.Ballot(1); !favour || !cast {
		t.Error("the vote is lost")
	}
	if favour, cast := a.x.Ballot(4); favour || cast {
		t.Error("a vote of a silent nation")
	}
	a.run(decideAt)
	if _, ok := a.x.Motion(); ok || len(a.x.ballots) != 0 {
		t.Error("the vote goes on")
	}
}

// The nation that has brought the fewest to a vote comes first, then the one with the highest reputation, then the first.
func TestAgendaOrder(t *testing.T) {
	a := newAssembly(t)
	order := func(want ...world.NationID) {
		t.Helper()
		var got []world.NationID
		for _, r := range a.x.Proposals(a.relations) {
			got = append(got, r.Proposer)
		}
		if !slices.Equal(got, want) {
			t.Errorf("the order is %v, want %v", got, want)
		}
	}
	propose := func(tick kernel.Tick) {
		for _, n := range []world.NationID{5, 3, 1, 4} {
			a.must(a.x.Propose(tick, Resolution{Kind: CondemnResolution, Proposer: n, Target: 2}))
		}
	}
	propose(1)
	order(1, 3, 4, 5)
	a.trust(4, 80)
	order(4, 1, 3, 5)
	a.run(voteAt)
	if r, _ := a.x.Motion(); r.Proposer != 4 {
		t.Errorf("the vote is about that of %d", r.Proposer)
	}
	order() // The others are gone.
	a.run(decideAt)
	propose(decideAt + 1)
	order(1, 3, 5, 4)
	a.trust(5, 71)
	a.run(decideAt + voteAt)
	a.run(2 * decideAt)
	propose(2*decideAt + 1)
	order(1, 3, 4, 5) // 4 has the higher reputation of those that had one.
}

func TestTooFewNations(t *testing.T) {
	a := newAssembly(t)
	a.must(a.x.Propose(1, Resolution{Kind: EmbargoResolution, Proposer: 1, Target: 2}))
	a.voters = a.voters[:2]
	a.run(voteAt)
	if _, ok := a.x.Motion(); ok || len(a.x.Proposals(a.relations)) != 0 {
		t.Error("two nations hold a Congress")
	}
	a.run(decideAt)
	if _, ok := a.x.Last(); ok {
		t.Error("a result without a vote")
	}
	a = newAssembly(t)
	a.vote(EmbargoResolution)
	a.voters = a.voters[:3]
	b := newAssembly(t)
	b.vote(EmbargoResolution)
	b.voters = b.voters[:2]
	if a.verdict() == Lapsed || b.verdict() != Lapsed {
		t.Error("three nations are enough, and two are not")
	}
	if o, _ := b.x.Last(); len(o.Votes) != 0 || o.Session != 1 || b.x.Wins(1) != 0 {
		t.Errorf("what lapsed is %+v", o)
	}
}

func TestForget(t *testing.T) {
	for name, tt := range map[string]struct {
		kind          ResolutionKind
		fallen        world.NationID
		voting, force bool // What stays.
	}{
		"the proposer of an embargo": {EmbargoResolution, 1, false, true},
		"the target of an embargo":   {EmbargoResolution, 2, false, false},
		"the claimant":               {ClaimResolution, 1, false, false},
		"the holder":                 {ClaimResolution, 2, false, true},
		"a voter":                    {EmbargoResolution, 3, true, true},
	} {
		a := newAssembly(t)
		r := a.vote(tt.kind)
		a.cast(3, true)
		a.x.Forget(voteAt+5, tt.fallen)
		if _, ok := a.x.Motion(); ok != tt.voting {
			t.Errorf("%s: voting = %v", name, ok)
		}
		if o, ok := a.x.Last(); ok == tt.voting || ok && (o.Verdict != Lapsed || o.Tick != voteAt+5 || o.Session != 1 || o.Resolution != r) {
			t.Errorf("%s: the last is %+v", name, o)
		}
		if _, cast := a.x.Ballot(3); cast {
			t.Errorf("%s: the vote stays", name)
		}
		a.x.force, a.x.until = []Resolution{r}, 1_000_000
		a.x.Forget(voteAt+6, tt.fallen)
		if _, _, ok := a.x.InForce(); ok != tt.force {
			t.Errorf("%s: in force = %v", name, ok)
		}
	}
	a := newAssembly(t)
	for _, r := range [][2]world.NationID{{1, 2}, {2, 3}, {3, 4}, {4, 1}} {
		a.must(a.x.Propose(1, Resolution{Kind: EmbargoResolution, Proposer: r[0], Target: r[1]}))
	}
	a.x.Forget(2, 1)
	if got := a.x.Proposals(a.relations); len(got) != 2 || got[0].Proposer != 2 || got[1].Proposer != 3 {
		t.Errorf("proposals = %+v", got)
	}
}

func TestAgenda(t *testing.T) {
	a := newAssembly(t)
	got := a.x.Agenda(0, a.relations, a.voters[:2])
	want := Agenda{Session: 1, Vote: voteAt, Decide: decideAt, Seats: []Seat{{1, 70, 0}, {2, 70, 0}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("agenda = %+v, want %+v", got, want)
	}
	r := a.vote(EmbargoResolution)
	for _, n := range a.voters[2:] {
		a.cast(n, true)
	}
	if got := a.x.Agenda(voteAt, a.relations, a.voters); got.Motion == nil || *got.Motion != r || got.Last != nil {
		t.Errorf("agenda = %+v", got)
	}
	a.verdict()
	if got := a.x.Agenda(decideAt, a.relations, a.voters); got.Motion != nil || got.Last == nil || got.InForce != nil || got.Session != 2 || got.Seats[0].Wins != 1 {
		t.Errorf("agenda = %+v", got)
	}
	a.x.Enforce(decideAt + 1)
	if got := a.x.Agenda(decideAt+1, a.relations, a.voters); got.InForce == nil || *got.InForce != r || got.Until != 2*decideAt+1 {
		t.Errorf("agenda = %+v", got)
	}
}

func TestRecognisedClaimIsCheap(t *testing.T) {
	x := newSummit(t, map[world.NationID]int64{2: 60})
	capital, other := x.enemys[0], x.enemys[1]
	var recognised world.ProvinceID
	x.x.UseCongress(func(n world.NationID, p world.ProvinceID) bool { return n == 2 && p == recognised })
	for _, tt := range []struct {
		recognised, province world.ProvinceID
		percent              int64
	}{{0, other, 100}, {other, other, 25}, {other, capital, 100}, {capital, capital, 25}} {
		full := x.x.province
		if tt.province == capital {
			full = x.x.capital
		}
		recognised = tt.recognised
		if got, want := x.x.Cost(x.w, x.wars, 2, 1, tt.province), (full*tt.percent+99)/100; got != want {
			t.Errorf("%+v costs %d, want %d", tt, got, want)
		}
	}
	recognised = other
	if x.x.Cost(x.w, x.wars, 3, 1, other) != x.x.province {
		t.Error("the claim of one is that of all")
	}
	x.x.claim, x.x.share = 80, 50 // Never dearer than what the nation holds.
	if got := x.x.Cost(x.w, x.wars, 2, 1, other); got != (x.x.province*50+99)/100 {
		t.Errorf("it costs %d", got)
	}
}

func TestCondemn(t *testing.T) {
	a := newAssembly(t)
	a.must(a.relations.Condemn(2))
	if got, _ := a.relations.Reputation(2); got != 50 {
		t.Errorf("reputation %d, want 50", got)
	}
	if got := a.relations.ReputationCauses(2); !slices.Equal(got, []Points{{Condemned, -20}}) {
		t.Errorf("causes = %v", got)
	}
	for _, n := range a.voters {
		if got, _ := a.relations.Relation(2, n); got != 0 {
			t.Errorf("the relation with %d is %d", n, got)
		}
	}
	if err := a.relations.Condemn(99); err == nil {
		t.Error("condemned nobody")
	}
}

func (a *assembly) encode(x *Congress) []byte {
	a.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), x)
	a.must(err)
	data, err := kernel.EncodeState(loop)
	a.must(err)
	return data
}

// fullCongress has something of everything, though not at a time that can be.
func fullCongress(t *testing.T) *assembly {
	t.Helper()
	a := newAssembly(t)
	a.vote(ClaimResolution)
	for _, n := range a.voters[2:] {
		a.cast(n, true)
	}
	a.verdict()
	r := Resolution{Kind: EmbargoResolution, Proposer: 3, Target: 4}
	a.x.motion, a.x.ballots = []Resolution{r}, []ballot{{1, true}, {2, false}}
	a.x.force, a.x.until = []Resolution{r}, 99
	return a
}

func TestCongressIsSaved(t *testing.T) {
	a := fullCongress(t)
	data := a.encode(a.x)
	read := newCongress(t, a.w, 7)
	if _, err := kernel.DecodeState(data, read); err != nil {
		t.Fatal(err)
	}
	a.must(read.Validate(a.w, anyone))
	read.revision = a.x.revision
	if !reflect.DeepEqual(a.x, read) {
		t.Errorf("read %+v, want %+v", read, a.x)
	}
	for _, path := range kerneltest.Unencoded(a.x, func() []byte { return a.encode(a.x) },
		"Congress.every", "Congress.voting", "Congress.end", "Congress.nations", "Congress.least", "Congress.revision") {
		t.Errorf("%s is not encoded", path)
	}
}

func TestValidateCongress(t *testing.T) {
	for name, damage := range map[string]func(*assembly, *Congress){
		"no kind":                  func(_ *assembly, x *Congress) { x.motion[0].Kind = 0 },
		"an unknown kind":          func(_ *assembly, x *Congress) { x.motion[0].Kind = resolutionKinds },
		"a minor proposer":         func(a *assembly, x *Congress) { x.motion[0].Proposer = minorOf(a.T, a.w) },
		"a target that is nobody":  func(_ *assembly, x *Congress) { x.motion[0].Target = 0 },
		"on itself":                func(_ *assembly, x *Congress) { x.motion[0].Target = x.motion[0].Proposer },
		"an embargo on a province": func(_ *assembly, x *Congress) { x.motion[0].Province = 1 },
		"a claim to nothing":       func(_ *assembly, x *Congress) { x.motion[0].Kind = ClaimResolution },
		"a claim to nowhere":       func(_ *assembly, x *Congress) { x.motion[0].Kind, x.motion[0].Province = ClaimResolution, 9999 },
		"two at a time":            func(_ *assembly, x *Congress) { x.motion = append(x.motion, x.motion[0]) },
		"a proposal during a vote": func(_ *assembly, x *Congress) { x.proposals = slices.Clone(x.motion) },
		"two proposals of one":     func(_ *assembly, x *Congress) { x.proposals, x.motion = append(x.motion, x.motion[0]), nil },
		"proposals out of order": func(_ *assembly, x *Congress) {
			other := x.motion[0]
			other.Proposer = 1
			x.proposals, x.motion = append(x.motion, other), nil
		},
		"votes without a vote":  func(_ *assembly, x *Congress) { x.motion = nil },
		"votes out of order":    func(_ *assembly, x *Congress) { slices.Reverse(x.ballots) },
		"the vote of a target":  func(_ *assembly, x *Congress) { x.ballots[1].nation = 4 },
		"a proposer that votes": func(_ *assembly, x *Congress) { x.ballots[1].nation = 3 },
		"more wins than votes":  func(_ *assembly, x *Congress) { x.delegates[0].wins = 2 },
		"no resolutions":        func(_ *assembly, x *Congress) { x.delegates[0].brought = 0 },
		"two results":           func(_ *assembly, x *Congress) { x.last = append(x.last, x.last[0]) },
		"effect of nothing":     func(_ *assembly, x *Congress) { x.last = nil },
		"effect of a refusal":   func(_ *assembly, x *Congress) { x.last[0].Verdict = Rejected },
		"no verdict":            func(_ *assembly, x *Congress) { x.pending, x.last[0].Verdict = false, 0 },
		"no session":            func(_ *assembly, x *Congress) { x.last[0].Session = 0 },
		"a vote without weight": func(_ *assembly, x *Congress) { x.last[0].Votes[0].Weight = 0 },
		"a vote twice":          func(_ *assembly, x *Congress) { x.last[0].Votes[0].Nation = 2 },
		"for ever":              func(_ *assembly, x *Congress) { x.until = 0 },
		"an end of nothing":     func(_ *assembly, x *Congress) { x.force = nil },
		"a lasting shame":       func(_ *assembly, x *Congress) { x.force[0].Kind = CondemnResolution },
	} {
		a := fullCongress(t)
		damage(a, a.x)
		if err := a.x.Validate(a.w, anyone); !errors.Is(err, ErrCongresses) {
			t.Errorf("%s: %v", name, err)
		}
	}
	a := fullCongress(t)
	for _, fallen := range []world.NationID{1, 3, 4} { // A voter, the proposer and the target.
		if err := a.x.Validate(a.w, func(n world.NationID) bool { return n != fallen }); !errors.Is(err, ErrCongresses) {
			t.Errorf("%d has fallen: %v", fallen, err)
		}
	}
}

func TestCongressNeedsBalance(t *testing.T) {
	if _, err := NewCongress(testRules(t, nil), calendar.Calendar{}); !errors.Is(err, ErrBalance) {
		t.Errorf("without numbers: %v", err)
	}
	if _, err := NewCongress(testRules(t, map[string]int64{
		"congress_years": 5, "congress_vote_years": 5, "congress_nations_minimum": 3, "congress_weight_minimum": 10,
	}), calendar.Calendar{}); !errors.Is(err, ErrBalance) {
		t.Errorf("a vote as long as the time between two: %v", err)
	}
}
