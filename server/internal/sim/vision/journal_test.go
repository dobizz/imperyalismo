package vision

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

const (
	aMinute = kernel.Tick(kernel.Economy)
	anHour  = kernel.Tick(kernel.Governance)
)

var fight = About{Kind: UnitsAttacked, Province: "home_a"}

func TestSameWithinAnHourIsOneEntry(t *testing.T) {
	t.Parallel()
	var j journal
	j.note(100, fight, 5, 0)
	j.note(100, fight, 6, 0)
	j.note(100+anHour, fight, 7, 0)
	j.note(100+anHour, About{Kind: UnitsAttacked, Province: "home_b"}, 8, 0)
	j.note(101+2*anHour, fight, 9, 0)
	want := journal{
		{About: fight, Place: 7, Spans: []Span{{From: 100, To: 100, Count: 2}, {From: 100 + anHour, To: 100 + anHour, Count: 1}}},
		{About: About{Kind: UnitsAttacked, Province: "home_b"}, Place: 8, Spans: []Span{{From: 100 + anHour, To: 100 + anHour, Count: 1}}},
		{About: fight, Place: 9, Spans: []Span{{From: 101 + 2*anHour, To: 101 + 2*anHour, Count: 1}}},
	}
	if !reflect.DeepEqual(j, want) {
		t.Errorf("the journal is %+v", j)
	}
}

// A long fight takes little room, and the longest pause in it is still to be seen.
func TestSpansKeepTheLongestPause(t *testing.T) {
	t.Parallel()
	var j journal
	for tick := kernel.Tick(0); tick < 100; tick++ {
		j.note(tick, fight, 1, 2)
	}
	for tick := 5 * aMinute; tick < 5*aMinute+50; tick++ {
		j.note(tick, fight, 1, 2)
	}
	if len(j) != 1 || len(j[0].Spans) != mostSpans {
		t.Fatalf("the journal is %+v", j)
	}
	if later, ok := j[0].Since(200, 10*aMinute); !ok || sum(later) != 50 {
		t.Errorf("after the pause: %+v", later)
	}
	if all, ok := j[0].Since(-1, 10*aMinute); !ok || sum(all) != 150 {
		t.Errorf("in all: %+v", all)
	}
	if _, ok := j[0].Since(5*aMinute+49, 10*aMinute); ok {
		t.Error("there is something after the end")
	}
}

func sum(e Entry) (count int64) {
	for _, s := range e.Spans {
		count += s.Count
	}
	return count
}

func TestWhatLasts(t *testing.T) {
	t.Parallel()
	hunger := About{Kind: Hunger, Province: "home_a"}
	var j journal
	j.end(5, hunger) // It began before the journal.
	j.begin(10, hunger, 0)
	j.begin(20, hunger, 0) // It goes on.
	part, ok := j[0].Since(40, 100)
	if !ok || !part.Going || !slices.Equal(part.Spans, []Span{{From: 40, To: 100, Count: 1, Amount: 60}}) {
		t.Errorf("while it lasts: %+v", part)
	}
	j.end(110, hunger)
	j.begin(200, hunger, 0)
	j.end(230, hunger)
	if len(j) != 1 || j[0].Going || !slices.Equal(j[0].Spans, []Span{{10, 110, 1, 100}, {200, 230, 1, 30}}) {
		t.Errorf("the journal is %+v", j)
	}
	for i := range kernel.Tick(6) { // Five at once while the last one goes on.
		j.begin(300+10*i, hunger, 0)
		j.end(305+10*i, hunger)
	}
	if len(j[0].Spans) != mostSpans || sum(j[0]) != 8 {
		t.Errorf("the journal is %+v", j)
	}
	j.begin(400+anHour, hunger, 0)
	if len(j) != 2 {
		t.Error("more than an hour later it is a new entry")
	}
}

// Nothing that happened before a tick may be in the part that belongs to the time from it on, not even as a number.
func TestFromLeavesOutWhatWasBefore(t *testing.T) {
	t.Parallel()
	over := Entry{About: fight, Spans: []Span{{10, 10, 1, 5}, {20, 40, 7, 9}, {50, 50, 2, 3}}}
	hunger := Entry{About: About{Kind: Hunger}, Going: true, Spans: []Span{{10, 30, 2, 15}, {35, 35, 4, 0}}}
	for name, tt := range map[string]struct {
		entry Entry
		tick  kernel.Tick
		want  []Span
	}{
		"all":                  {over, 10, over.Spans},
		"on both sides":        {over, 30, []Span{{50, 50, 2, 3}}},
		"at the tick":          {over, 50, []Span{{50, 50, 2, 3}}},
		"nothing":              {over, 51, nil},
		"it goes on":           {hunger, 100, []Span{{100, 100, 1, 0}}},
		"it went on and stops": {Entry{About: hunger.About, Spans: hunger.Spans}, 100, nil},
		"it began later":       {hunger, 35, []Span{{35, 35, 4, 0}}},
	} {
		got, ok := tt.entry.From(tt.tick)
		if !slices.Equal(got.Spans, tt.want) || ok != (len(tt.want) > 0) || got.About != tt.entry.About {
			t.Errorf("%s: %+v, %t, want %+v", name, got, ok, tt.want)
		}
	}
	own, _ := hunger.From(100)
	if part, ok := own.Since(100, 160); !ok || !slices.Equal(part.Spans, []Span{{100, 160, 1, 60}}) {
		t.Errorf("what goes on is told as %+v", part)
	}
}

func TestWhatWaitsLeavesNoTrace(t *testing.T) {
	t.Parallel()
	var j journal
	call := About{Kind: CallWaiting, Nation: "nation_b", Enemy: "nation_c"}
	j.begin(10, call, 0)
	j.begin(10, About{Kind: Insolvency}, 0)
	j.close(50)
	if len(j) != 1 || j[0].Kind != Insolvency || j[0].Going {
		t.Errorf("the journal is %+v", j)
	}
}

// The oldest of the least important goes first, and nothing older than a week stays.
func TestLimitsOfAJournal(t *testing.T) {
	t.Parallel()
	var j journal
	put := func(tick kernel.Tick, kind EntryKind, rule int) {
		j.note(tick, About{Kind: kind, Rule: uint32(rule)}, 0, 0) //nolint:gosec // Small.
	}
	put(1, WarDeclared, 0)
	put(2, RuleActed, 0)
	put(3, RuleActed, 1)
	put(4, TechnologyLearned, 0)
	for i := range mostEntries - 4 {
		put(5, TreatySigned, i)
	}
	put(6, TreatySigned, mostEntries)
	put(7, TreatySigned, mostEntries+1)
	if len(j) != mostEntries || j[0].Kind != WarDeclared || j[1].Kind != TechnologyLearned {
		t.Errorf("%d entries, of which the first are %+v", len(j), j[:2])
	}
	put(8, RuleActed, 7)
	if len(j) != mostEntries || j[1].Kind != TechnologyLearned {
		t.Error("something important went before something new that matters less")
	}
	put(9, WarDeclared, 1)
	put(10, WarDeclared, 2)
	if j[1].Kind != TreatySigned || j[1].Rule != 1 {
		t.Errorf("the second is %+v", j[1])
	}
	j.begin(11, About{Kind: Insolvency}, 0)
	j.prune(7 + JournalTicks)
	if len(j) != 4 {
		t.Errorf("%d are left after a week", len(j))
	}
}

// randomJournal returns one that could come from a match.
func randomJournal(random *rand.Rand, n *names, last kernel.Tick) journal {
	var j journal
	pick := func(list []string) string { return list[random.IntN(len(list))] }
	for tick := kernel.Tick(0); tick <= last; tick += kernel.Tick(random.IntN(400)) {
		about := About{
			Kind:   EntryKind(1 + random.UintN(entryKinds)), //nolint:gosec // Small.
			Nation: pick(n.nationKeys), Enemy: pick(n.nationKeys[:2]),
			Province: pick(n.provinceKeys[:3]), Thing: pick([]string{"", "grain"}), Rule: random.Uint32N(3),
			Topic: uint8(random.UintN(2)), Reason: uint8(random.UintN(2)), //nolint:gosec // Small.
		}
		switch {
		case !about.Kind.Lasts():
			j.note(tick, about, random.Int32N(hexCount), random.Int64N(1000))
		case random.IntN(2) == 0:
			j.begin(tick, about, 0)
		default:
			for _, e := range j {
				if e.Going {
					j.end(tick, e.About)
					break
				}
			}
		}
	}
	return j
}

func TestJournalInSavedMemory(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	v := start(w, ranges(1))
	v.Update(20_000)
	random := rand.New(rand.NewPCG(4, 4)) //nolint:gosec // Any numbers will do.
	v.nations[1].journal = randomJournal(random, v.names, v.tick)
	v.nations[3].journal = randomJournal(random, v.names, v.tick)
	saved := v.AppendMemory(nil)
	restored, err := Restore(w, ranges(1), saved)
	if err != nil {
		t.Fatal(err)
	}
	for n := world.NationID(1); n < 5; n++ {
		if got, want := restored.Journal(n), v.Journal(n); !reflect.DeepEqual(got, want) || (n%2 == 1) != (len(want) > 10) {
			t.Errorf("nation %d has %d entries of %d again", n, len(got), len(want))
		}
	}
	if !slices.Equal(restored.AppendMemory(nil), saved) {
		t.Error("the memory changed")
	}
	// A copy for one nation is for its rules, which do not read.
	if part, err := Restore(w, ranges(1), v.AppendMemoryOf(nil, 1)); err != nil || len(part.Journal(1))+len(part.Journal(3)) > 0 {
		t.Errorf("a copy has a journal, or %v", err)
	}
	if v.Journal(99) != nil {
		t.Error("no nation has a journal")
	}
	list := v.Journal(1)
	list[0].Spans[0].Count += 7
	if v.nations[1].journal[0].Spans[0].Count == list[0].Spans[0].Count {
		t.Error("the caller can change the journal")
	}
	for range 200 { // Nothing panics.
		data := slices.Clone(saved)
		data[len(data)-1-random.IntN(5000)] = byte(random.IntN(256)) //nolint:gosec // Fits.
		if _, err := Restore(w, ranges(1), data); err != nil && !errors.Is(err, ErrMemory) {
			t.Fatal(err)
		}
	}
}

// A full journal, in which everything happened as often as an entry can tell, takes little room in a snapshot.
func TestSizeOfAFullJournal(t *testing.T) {
	t.Parallel()
	var j journal
	for i := range mostEntries {
		e := Entry{
			About: About{Kind: RuleFailed, Nation: "alpha", Province: "home_a", Thing: "a_long_name_of_a_good", Rule: 40, Topic: 5, Reason: 16},
			Place: hexCount,
		}
		for k := range kernel.Tick(mostSpans) {
			from := 60*24*anHour + kernel.Tick(i)*aMinute + k*30*anHour
			e.Spans = append(e.Spans, Span{From: from, To: from + 20*anHour, Count: 1000, Amount: int64(20 * anHour)})
		}
		j = append(j, e)
	}
	data := j.append(nil, newNames(worldtest.New()))
	t.Logf("%d bytes", len(data))
	if len(data) > 25_000 {
		t.Errorf("a full journal takes %d bytes", len(data))
	}
}

func TestDamagedJournals(t *testing.T) {
	t.Parallel()
	n := newNames(worldtest.New())
	entry := func(numbers ...uint64) []uint64 { return append([]uint64{1}, numbers...) }
	for name, numbers := range map[string][]uint64{
		"no kind":               entry(0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 0, 1, 0),
		"unknown kind":          entry(entryKinds+1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 0, 1, 0),
		"unknown nation":        entry(1, 99, 0, 0, 0, 0, 0, 0, 0, 2, 1, 0, 1, 0),
		"long thing":            entry(1, 0, 0, 0, 99, 0, 0, 0, 0, 2, 1, 0, 1, 0),
		"no span":               entry(1, 0, 0, 0, 0, 0, 0, 0, 0, 0),
		"from the future":       entry(1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 101, 0, 1, 0),
		"a moment that goes on": entry(1, 0, 0, 0, 0, 0, 0, 0, 0, 3, 1, 0, 1, 0),
		"too many":              {mostEntries + 1},
	} {
		r := &reader{data: binaryNumbers(numbers...)}
		if r.journal(100, n); !r.failed {
			t.Errorf("%s is read", name)
		}
	}
	good := &reader{data: binaryNumbers(entry(1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 0, 1, 0)...)}
	if j := good.journal(100, n); good.failed || len(j) != 1 || len(good.data) > 0 {
		t.Errorf("a good one is %+v", j)
	}
}

func TestImportanceOfKinds(t *testing.T) {
	t.Parallel()
	for kind, want := range map[EntryKind]Importance{
		WarDeclared: Critical, LoanDefault: Critical, TownBesieged: Important, RuleFailed: Important,
		CongressAccused: Critical, CongressAgainst: Critical, CongressVote: Important, CongressDecided: Important, CongressEmbargoOver: Normal,
		PortBlockaded: Important, CargoLost: Important, CargoCaptured: Normal, HistoryQuestion: Important, HistoryDecided: Important, HistoryHappened: Normal,
		Liquidated: Critical, NationEliminated: Important, ThirdAnnexed: Normal, UnitsAttacked: Normal, BuildingFinished: Minor, RuleActed: Minor,
	} {
		if kind.Importance() != want {
			t.Errorf("kind %d has importance %d", kind, kind.Importance())
		}
	}
	if HistoryDecided != entryKinds {
		t.Errorf("there are %d kinds, and the last is %d", entryKinds, HistoryDecided)
	}
}
