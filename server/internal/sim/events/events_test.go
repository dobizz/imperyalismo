package events

import (
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unsafe"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

const hour = kernel.Tick(kernel.Governance)

// scene is an invented match in which 1 day has 300 years, so a year has 1,440 ticks.
type scene struct {
	*testing.T
	*Events
	match Match
	tick  kernel.Tick
}

// entry writes an event that happens in 1501 or 1502 and makes nation_a pay nation_b 10 money. The extra
// lines come on top.
func entry(key, extra string) string {
	return fmt.Sprintf(`- key: %s
  name: Test
  sources: ["Test fixture, not a real source"]
  text: Test
  window: {from: 1501, to: 1502}
  actors: [nation_a, nation_b]
  effects: [{kind: transfer_money, nation: nation_a, other: nation_b, money: 10}]
%s`, key, extra)
}

const question = `  choices:
    - {key: pay, name: Pay, effects: [{kind: transfer_money, nation: nation_a, other: nation_b, money: 100}]}
    - {key: fight, name: Fight, effects: [{kind: relation, nation: nation_a, other: nation_b, cause: war_declared}]}
  default: fight
  timeout_hours: 2
`

func load(t *testing.T, events string) *content.Set {
	t.Helper()
	files := worldtest.Files()
	balance, err := os.ReadFile("../../../../content/balance/diplomacy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files["balance/a.yaml"] = &fstest.MapFile{Data: append(balance, "- {key: relation_magic, value: 1}\n"...)}
	files["goods/a.yaml"] = &fstest.MapFile{Data: []byte("- {key: wood, name: W, tier: raw}\n")}
	files["buildings/a.yaml"] = &fstest.MapFile{Data: []byte(
		"- {key: camp, name: C, cost: {money: 1}, build_time: 1, extracts: [{good: wood, amount: 1, labour: 1}]}\n")}
	files["events/a.yaml"] = &fstest.MapFile{Data: []byte(events)}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// newScene starts a match of the given nations, each with 1,000 money and 1,000 wood. By default nation_a
// has ID 1 and nation_b ID 2.
func newScene(t *testing.T, events string, nations ...string) *scene {
	t.Helper()
	if len(nations) == 0 {
		nations = []string{"nation_a", "nation_b", "nation_c"}
	}
	set := load(t, events)
	s := &scene{T: t}
	var err error
	s.Events, err = New(set)
	s.must(err)
	s.match.World, err = world.New(set, nations)
	s.must(err)
	s.match.AddUnit = s.match.World.AddUnit
	s.match.Calendar, err = calendar.New(1)
	s.must(err)
	s.match.Ledger = economy.NewLedger(set)
	var ids []world.NationID
	for n := range s.match.World.Nations() {
		ids = append(ids, n.ID)
		s.give(n.ID, economy.Money, 1000)
		s.give(n.ID, "wood", 1000)
	}
	s.match.Relations, err = diplomacy.NewRelations(set, ids)
	s.must(err)
	return s
}

func (s *scene) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *scene) give(n world.NationID, asset economy.Asset, amount kernel.Quantity) {
	s.Helper()
	s.must(s.match.Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(n), Asset: asset, Amount: amount, Reason: economy.Endowment,
	}))
}

func (s *scene) held(n world.NationID, asset economy.Asset) kernel.Quantity {
	return s.match.Ledger.Balance(economy.NationAccount(n), asset)
}

// until runs every economy tick up to and including the last one.
func (s *scene) until(last kernel.Tick) {
	s.Helper()
	for s.tick+300 <= last {
		s.tick += 300
		s.must(s.Run(s.match, s.tick))
		s.must(s.match.Ledger.Check())
	}
}

// Run is a method of testing.T too.
func (s *scene) Run(m Match, tick kernel.Tick) error { return s.Events.Run(m, tick) }

// open reports whether nation_a can still choose.
func (s *scene) open(tick kernel.Tick) bool {
	_, _, err := s.find(s.match, tick, 1, "e", "pay")
	return err == nil
}

func (s *scene) times(key string) int64 {
	for _, r := range s.history {
		if r.key == key {
			return r.times
		}
	}
	return 0
}

// setOwner gives the provinces of one nation to another. No rule can do that yet. With keys, it gives only
// those provinces.
func (s *scene) setOwner(from, to world.NationID, keys ...string) {
	rows := reflect.ValueOf(s.match.World).Elem().FieldByName("provinces").FieldByName("rows")
	for i := range rows.Len() {
		p := (*world.Province)(unsafe.Pointer(rows.Index(i).UnsafeAddr())) //nolint:gosec // The type is the row's own.
		if p.Owner == from && (len(keys) == 0 || slices.Contains(keys, p.Key)) {
			p.Owner = to
		}
	}
}

func TestHappensOnceInItsWindow(t *testing.T) {
	s := newScene(t, entry("e", ""))
	s.until(1439) // The last tick of 1500.
	if s.times("e") != 0 {
		t.Error("it happened too early")
	}
	s.until(1500)
	if s.times("e") != 1 || s.held(1, economy.Money) != 990 || s.held(2, economy.Money) != 1010 {
		t.Errorf("after 1501 began: %d times, %d money", s.times("e"), s.held(1, economy.Money))
	}
	s.until(6000)
	if s.times("e") != 1 || s.held(1, economy.Money) != 990 {
		t.Error("it happened again")
	}

	late := newScene(t, entry("e", ""))
	late.tick = 3 * 1440
	late.until(9000)
	if late.times("e") != 0 {
		t.Error("it happened after its window")
	}
}

// This is the first check of task P9-03.
func TestMissingActor(t *testing.T) {
	for name, nations := range map[string][]string{
		"first":  {"nation_b", "nation_c"},
		"second": {"nation_a", "nation_c"},
	} {
		s := newScene(t, entry("e", ""), nations...)
		s.until(9000)
		if len(s.history) != 0 {
			t.Errorf("it happened without its %s actor", name)
		}
	}
	s := newScene(t, entry("e", ""))
	s.setOwner(2, 3)
	s.until(9000)
	if len(s.history) != 0 {
		t.Error("it happened with an actor that has lost all its land")
	}
}

func TestActorLeavesWhileWaiting(t *testing.T) {
	s := newScene(t, entry("e", question))
	s.until(1500)
	s.setOwner(2, 3)
	if s.open(s.tick) {
		t.Error("the question is open without the other actor")
	}
	s.until(1500 + 3*hour)
	if v, _ := s.match.Relations.Relation(1, 2); v != 0 || s.held(1, economy.Money) != 990 || len(s.Questions(s.match, 1)) != 0 {
		t.Errorf("the default applied without the other actor: relation %d", v)
	}
}

// This is the second check of task P9-03.
func TestUnansweredChoiceTakesItsDefault(t *testing.T) {
	s := newScene(t, entry("e", question))
	s.until(1500)
	questions := s.Questions(s.match, 1)
	if len(questions) != 1 || questions[0].Event.Key != "e" || questions[0].Deadline != 1500+2*hour {
		t.Fatalf("questions = %+v", questions)
	}
	if len(s.Questions(s.match, 2)) != 0 {
		t.Error("the other actor is asked too")
	}
	s.until(1500 + 2*hour - 300)
	if v, _ := s.match.Relations.Relation(1, 2); v != 0 || !s.open(s.tick) {
		t.Errorf("before the time was over: relation %d", v)
	}
	if s.open(1500 + 2*hour) {
		t.Error("a choice is possible at the deadline")
	}
	s.until(1500 + 2*hour)
	if v, _ := s.match.Relations.Relation(1, 2); v != -80 || s.held(1, economy.Money) != 990 {
		t.Errorf("after the default: relation %d, %d money", v, s.held(1, economy.Money))
	}
	s.until(1500 + 5*hour)
	if v, _ := s.match.Relations.Relation(1, 2); v != -80 || s.times("e") != 1 {
		t.Error("the default applied again")
	}
}

func TestChoose(t *testing.T) {
	s := newScene(t, entry("e", question)+entry("f", ""))
	refused := func(nation world.NationID, event, choice string) {
		t.Helper()
		if err := s.Choose(s.match, s.tick, nation, event, choice); !errors.Is(err, ErrNoChoice) {
			t.Errorf("%d chooses %s in %s: %v", nation, choice, event, err)
		}
	}
	refused(1, "e", "pay") // It has not happened yet.
	s.until(1500)
	refused(2, "e", "pay")
	refused(3, "e", "pay")
	refused(1, "e", "run")
	refused(1, "f", "pay")
	refused(1, "g", "pay")
	if s.held(1, economy.Money) != 980 {
		t.Fatal("a refused choice changed something")
	}
	s.must(s.Choose(s.match, 1501, 1, "e", "pay"))
	if s.held(1, economy.Money) != 880 || s.held(2, economy.Money) != 1120 {
		t.Errorf("%d and %d money", s.held(1, economy.Money), s.held(2, economy.Money))
	}
	refused(1, "e", "pay")
	s.until(1500 + 3*hour)
	if v, _ := s.match.Relations.Relation(1, 2); v != 0 {
		t.Error("the default applied after a choice")
	}
}

func TestRepeats(t *testing.T) {
	s := newScene(t, strings.Replace(entry("e", "  times: 3\n  every_years: 2\n"), "to: 1502", "to: 1520", 1))
	s.until(1500 + 2*1440 - 180) // 4200 is less than two years after 1500.
	if s.times("e") != 1 {
		t.Errorf("%d times after less than two years", s.times("e"))
	}
	s.until(4500)
	if s.times("e") != 2 {
		t.Errorf("%d times after two years", s.times("e"))
	}
	s.until(21 * 1440)
	if s.times("e") != 3 || s.held(1, economy.Money) != 970 {
		t.Errorf("%d times in all, %d money", s.times("e"), s.held(1, economy.Money))
	}
}

func TestConditions(t *testing.T) {
	const home, foreign = "province_1_17", "province_1_1"
	none := func(*scene) {}
	for name, tt := range map[string]struct {
		condition string
		prepare   func(*scene) // Makes the condition hold.
		spoil     func(*scene) // Makes it not hold.
	}{
		"owns province": {
			// Its other land stays, so the nation is still in the game.
			"kind: owns_province, nation: nation_a, province: " + home, none, func(s *scene) { s.setOwner(1, 3, home) },
		},
		"owns a foreign province": {
			"kind: owns_province, nation: nation_a, province: " + foreign + ", not: true", none,
			func(s *scene) { s.setOwner(2, 1); s.setOwner(3, 2) },
		},
		"relation": {
			"kind: relation_at_least, nation: nation_a, other: nation_b, value: 40",
			func(s *scene) { s.must(s.match.Relations.Record(diplomacy.Alliance, 2, 1)) }, none,
		},
		"reputation": {
			"kind: reputation_at_least, nation: nation_b, value: 70",
			none, func(s *scene) { s.must(s.match.Relations.Record(diplomacy.TreatyBroken, 2, 1)) },
		},
		"stock":         {"kind: stock_at_least, nation: nation_a, good: wood, amount: 1001", func(s *scene) { s.give(1, "wood", 1) }, none},
		"treasury":      {"kind: treasury_at_least, nation: nation_a, money: 1001", func(s *scene) { s.give(1, economy.Money, 1) }, none},
		"poor treasury": {"kind: treasury_at_least, nation: nation_a, money: 1001, not: true", none, func(s *scene) { s.give(1, economy.Money, 1) }},
	} {
		t.Run(name, func(t *testing.T) {
			event := entry("e", "  conditions: [{"+tt.condition+"}]\n")
			yes, no := newScene(t, event), newScene(t, event)
			tt.prepare(yes)
			tt.spoil(no)
			yes.until(1500)
			no.until(6000)
			if yes.times("e") != 1 || no.times("e") != 0 {
				t.Errorf("it happened %d times with the condition and %d without", yes.times("e"), no.times("e"))
			}
		})
	}
}

func TestEventsDependOnEachOther(t *testing.T) {
	s := newScene(t, entry("a_after", "  conditions: [{kind: event_happened, event: first}]\n")+
		entry("b_never", "  conditions: [{kind: event_happened, event: first}, {kind: event_happened, event: z_other}]\n")+
		entry("first", "")+strings.Replace(entry("z_other", ""), "1501, to: 1502", "1510, to: 1510", 1))
	s.until(1500)
	if s.times("first") != 1 || s.times("a_after") != 0 {
		t.Error("the first event must come first")
	}
	s.until(9000)
	if s.times("a_after") != 1 || s.times("b_never") != 0 {
		t.Errorf("after the first: %d, without the other: %d", s.times("a_after"), s.times("b_never"))
	}
}

func TestEffects(t *testing.T) {
	effect := func(text string) *scene {
		s := newScene(t, strings.Replace(entry("e", ""), "kind: transfer_money, nation: nation_a, other: nation_b, money: 10", text, 1))
		s.until(1500)
		return s
	}
	if s := effect("kind: lose_good, nation: nation_a, good: wood, percent: 25"); s.held(1, "wood") != 750 ||
		s.match.Ledger.Flow(economy.Loss, "wood") != 250 {
		t.Errorf("wood left: %d", s.held(1, "wood"))
	}
	if s := effect("kind: transfer_good, nation: nation_a, other: nation_b, good: wood, amount: 300"); s.held(1, "wood") != 700 || s.held(2, "wood") != 1300 {
		t.Errorf("wood: %d and %d", s.held(1, "wood"), s.held(2, "wood"))
	}
	// No one can pay more than they have.
	if s := effect("kind: transfer_money, nation: nation_a, other: nation_b, money: 5000"); s.held(1, economy.Money) != 0 || s.held(2, economy.Money) != 2000 {
		t.Errorf("money: %d and %d", s.held(1, economy.Money), s.held(2, economy.Money))
	}
	if s := effect("kind: lose_good, nation: nation_a, good: wood, percent: 100}, {kind: transfer_good, nation: nation_a, other: nation_b, good: wood, amount: 1"); s.held(1, "wood") != 0 || s.held(2, "wood") != 1000 {
		t.Error("wood came from nowhere")
	}
	units := func(s *scene) (n int) {
		for u := range s.match.World.Units() {
			p, _ := s.match.World.Province(s.match.World.Tile(u.Hex).Province)
			if town, _ := s.match.World.Town(p.Town); u.Owner != 1 || p.Key != "province_1_17" || town.Hex != u.Hex {
				t.Errorf("unit %+v", u)
			}
			n++
		}
		return n
	}
	if n := units(effect("kind: units, nation: nation_a, unit: test_unit, province: province_1_17, count: 3")); n != 3 {
		t.Errorf("%d units, want 3", n)
	}
	if n := units(effect("kind: units, nation: nation_a, unit: test_unit, province: province_1_1, count: 3")); n != 0 {
		t.Errorf("%d units in a foreign town", n)
	}
}

func TestUnknownCause(t *testing.T) {
	magic := strings.Replace(entry("e", ""), "transfer_money, nation: nation_a, other: nation_b, money: 10", "relation, nation: nation_a, other: nation_b, cause: magic", 1)
	for _, event := range []string{magic, entry("e", strings.Replace(question, "war_declared", "magic", 1))} {
		if _, err := New(load(t, event)); !errors.Is(err, ErrContent) {
			t.Errorf("New() = %v, want ErrContent", err)
		}
	}
}

// A mistake in the state stops the match.
func TestErrorsStopTheMatch(t *testing.T) {
	broken := func(s *scene) {
		var err error
		s.match.Relations, err = diplomacy.NewRelations(s.match.World.Content(), nil)
		s.must(err)
	}
	fight := strings.Replace(entry("e", ""), "transfer_money, nation: nation_a, other: nation_b, money: 10", "relation, nation: nation_a, other: nation_b, cause: gift", 1)
	s := newScene(t, fight)
	broken(s)
	if err := s.Run(s.match, 1500); !errors.Is(err, diplomacy.ErrNation) {
		t.Errorf("an effect at once: %v", err)
	}
	s = newScene(t, entry("e", question))
	s.until(1500)
	broken(s)
	if err := s.Choose(s.match, 1501, 1, "e", "fight"); !errors.Is(err, diplomacy.ErrNation) {
		t.Errorf("a choice: %v", err)
	}
	s = newScene(t, entry("e", question))
	s.until(1500)
	broken(s)
	if err := s.Run(s.match, 1500+2*hour); !errors.Is(err, diplomacy.ErrNation) {
		t.Errorf("a default: %v", err)
	}
	s = newScene(t, strings.Replace(entry("e", ""), "transfer_money, nation: nation_a, other: nation_b, money: 10", "units, nation: nation_a, unit: test_unit, province: province_1_17, count: 1", 1))
	last := reflect.ValueOf(s.match.World).Elem().FieldByName("units").FieldByName("last")
	*(*world.UnitID)(unsafe.Pointer(last.UnsafeAddr())) = math.MaxUint32 //nolint:gosec // The type is the field's own.
	if err := s.Run(s.match, 1500); err == nil {
		t.Error("no error without unit IDs")
	}
}

func (s *scene) save() []byte {
	s.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), s.Events)
	s.must(err)
	data, err := kernel.EncodeState(loop)
	s.must(err)
	return data
}

func (s *scene) restore(data []byte) (*Events, error) {
	s.Helper()
	fresh, err := New(s.content)
	s.must(err)
	_, err = kernel.DecodeState(data, fresh)
	return fresh, err
}

// A restart neither repeats an event nor forgets a question.
func TestRestart(t *testing.T) {
	s := newScene(t, entry("e", question)+entry("f", ""))
	s.until(1500)
	var err error
	s.Events, err = s.restore(s.save())
	s.must(err)
	s.until(1800)
	if s.times("e") != 1 || s.times("f") != 1 || s.held(1, economy.Money) != 980 || len(s.Questions(s.match, 1)) != 1 {
		t.Errorf("history after the restart: %+v", s.history)
	}
	s.until(1500 + 2*hour)
	if v, _ := s.match.Relations.Relation(1, 2); v != -80 {
		t.Error("the default did not apply after the restart")
	}
}

func TestSavedHistory(t *testing.T) {
	s := newScene(t, entry("e", question)+entry("f", ""))
	s.until(1500)
	for _, path := range kerneltest.Unencoded(s.Events, s.save, "Events.content", "Events.revision") {
		t.Errorf("%s is not encoded", path)
	}
	data := s.save()
	for size := range data {
		if _, err := s.restore(data[:size]); !errors.Is(err, kernel.ErrEncoding) {
			t.Fatalf("%d of %d bytes: %v", size, len(data), err)
		}
	}
	for name, damage := range map[string]func(h []record){
		"unknown event":           func(h []record) { h[0].key = "d" },
		"event twice":             func(h []record) { h[0].key = "f" },
		"never":                   func(h []record) { h[0].times = 0 },
		"too often":               func(h []record) { h[0].times = 2 },
		"before the match":        func(h []record) { h[0].last = -1 },
		"question without choice": func(h []record) { h[1].open = true },
		"answer that is open":     func(h []record) { h[0].answer = "pay" },
		"unknown answer":          func(h []record) { h[0].open, h[0].answer = false, "run" },
		"not the default":         func(h []record) { h[0].open, h[0].answer, h[0].byDefault = false, "pay", true },
		"default of nothing":      func(h []record) { h[1].byDefault = true },
		"other actors":            func(h []record) { h[0].touched = h[0].touched[:1] },
		"never touched the first": func(h []record) { h[0].touched[0] = 0 },
		"touched before time":     func(h []record) { h[0].touched[1] = -1 },
	} {
		x, err := s.restore(data)
		s.must(err)
		damage(x.history)
		s.Events = x
		if _, err := s.restore(s.save()); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v, want ErrEncoding", name, err)
		}
	}
}

// The events that ship with the game must fit the rules.
func TestRepositoryEvents(t *testing.T) {
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(set); err != nil {
		t.Error(err)
	}
}

// Nobody joins in an occupied province.
func TestNoUnitsInAnOccupiedProvince(t *testing.T) {
	text := "kind: units, nation: nation_a, unit: test_unit, province: province_1_17, count: 3"
	s := newScene(t, strings.Replace(entry("e", ""), "kind: transfer_money, nation: nation_a, other: nation_b, money: 10", text, 1))
	for p := range s.match.World.Provinces() {
		if p.Key == "province_1_17" {
			s.must(s.match.World.Occupy(p.ID, 2, 0))
		}
	}
	s.until(1500)
	for u := range s.match.World.Units() {
		t.Errorf("unit %+v", u)
	}
}

// heard returns what a nation knows: each event with its tick and the answer.
func (s *scene) heard(nation world.NationID) string {
	var list []string
	for _, o := range s.Happened(s.match, nation) {
		text := fmt.Sprintf("%s at %d", o.Event.Key, o.Tick)
		if o.Answer != "" {
			text += " " + o.Answer
		}
		if o.ByDefault {
			text += " by default"
		}
		list = append(list, text)
	}
	return strings.Join(list, ", ")
}

func (s *scene) wantHeard(name string, a, b, c string) {
	s.Helper()
	for n, want := range []string{a, b, c} {
		if got := s.heard(world.NationID(n + 1)); got != want { //nolint:gosec // At most 3.
			s.Errorf("%s: nation %d knows %q, want %q", name, n+1, got, want)
		}
	}
}

const quiet = "effects: [{kind: transfer_money, nation: nation_a, other: nation_b, money: 10}]"

// The first actor always knows, others only once the event has changed something of theirs, and those that are no actors
// never. Only the first is told of the question and the answer.
func TestWhoHearsOfAnEvent(t *testing.T) {
	s := newScene(t, entry("e", question))
	s.wantHeard("before", "", "", "")
	s.until(1500)
	s.wantHeard("touched at once", "e at 1500", "e at 1500", "")
	if s.Questions(s.match, 2) != nil || s.Questions(s.match, 3) != nil {
		t.Error("another nation learns that there is a question")
	}
	before := s.Revision()
	s.must(s.Choose(s.match, 1700, 1, "e", "pay"))
	if s.Revision() == before {
		t.Error("the revision stays after an answer")
	}
	s.wantHeard("answered", "e at 1500 pay", "e at 1500", "")

	lose := strings.Replace(entry("e", question), quiet, "effects: [{kind: lose_good, nation: nation_a, good: wood, percent: 10}]", 1)
	s = newScene(t, lose)
	s.until(1500)
	s.wantHeard("nothing for the other yet", "e at 1500", "", "")
	s.until(1500 + 2*hour)
	s.wantHeard("touched by the default", "e at 1500 fight by default", fmt.Sprintf("e at %d", 1500+2*hour), "")

	s = newScene(t, lose)
	s.until(1500)
	s.must(s.match.Ledger.Move(economy.Transfer{
		From: economy.NationAccount(1), To: economy.Outside, Asset: economy.Money, Amount: 1000, Reason: economy.Training,
	}))
	s.must(s.Choose(s.match, 1600, 1, "e", "pay"))
	s.wantHeard("an effect that changes nothing", "e at 1500 pay", "", "")

	s = newScene(t, entry("e", question))
	s.until(1500)
	s.setOwner(2, 3)
	s.until(1800)
	s.wantHeard("closed without an answer", "e at 1500", "e at 1500", "")
}

// An event that repeats does not take back what somebody knows of the last time, which would tell that it happened again.
func TestHearingOfAnEventThatRepeats(t *testing.T) {
	s := newScene(t, strings.Replace(entry("e", "  times: 3\n  every_years: 2\n"), "to: 1502", "to: 1520", 1))
	s.until(1500)
	s.must(s.match.Ledger.Move(economy.Transfer{
		From: economy.NationAccount(1), To: economy.Outside, Asset: economy.Money, Amount: 985, Reason: economy.Training,
	}))
	s.until(4500)
	s.wantHeard("the second time", "e at 4500", "e at 4500", "")
	s.until(21 * 1440)
	if s.times("e") != 3 {
		t.Fatalf("it happened %d times", s.times("e"))
	}
	s.wantHeard("the third time, without any money left", fmt.Sprintf("e at %d", s.history[0].last), "e at 4500", "")
}

// The kind of a condition decides whether another actor may learn that it held.
func TestConditionsThatOthersMayNotKnow(t *testing.T) {
	for name, tt := range map[string]struct {
		conditions string
		hears      bool
	}{
		"none":                              {"", true},
		"the land of the first":             {"{kind: owns_province, nation: nation_a, province: province_1_17}", true},
		"a relation of its own":             {"{kind: relation_at_least, nation: nation_a, other: nation_b, value: -9}", true},
		"a reputation":                      {"{kind: reputation_at_least, nation: nation_a, value: 1}", true},
		"its own stock":                     {"{kind: stock_at_least, nation: nation_b, good: wood, amount: 1}", true},
		"its own treasury":                  {"{kind: treasury_at_least, nation: nation_b, money: 5000, not: true}", true},
		"the stock of the first":            {"{kind: stock_at_least, nation: nation_a, good: wood, amount: 1}", false},
		"the treasury of the first":         {"{kind: treasury_at_least, nation: nation_a, money: 5000, not: true}", false},
		"the relation of two others":        {"{kind: relation_at_least, nation: nation_a, other: nation_c, value: -9}", false},
		"one that is fine and one that not": {"{kind: reputation_at_least, nation: nation_a, value: 1}, {kind: stock_at_least, nation: nation_a, good: wood, amount: 1}", false},
		"an event that it knows of":         {"{kind: event_happened, event: d_known}", true},
		"an event that it does not know":    {"{kind: event_happened, event: d_secret}", false},
		"an event that did not happen":      {"{kind: event_happened, event: z_never, not: true}", false},
	} {
		t.Run(name, func(t *testing.T) {
			event := strings.Replace(entry("e", "  conditions: ["+tt.conditions+"]\n"), "nation_b]", "nation_b, nation_c]", 1)
			s := newScene(t, event+entry("d_known", "")+
				entry("d_secret", "  conditions: [{kind: treasury_at_least, nation: nation_a, money: 1}]\n")+
				strings.Replace(entry("z_never", ""), "1501, to: 1502", "1510, to: 1510", 1))
			s.until(1500)
			if s.times("e") != 1 {
				t.Fatal("it did not happen")
			}
			hears := func(n world.NationID) bool {
				return slices.ContainsFunc(s.Happened(s.match, n), func(o Occurrence) bool { return o.Event.Key == "e" })
			}
			if !hears(1) || hears(2) != tt.hears || hears(3) {
				t.Errorf("they hear of it: %t, %t and %t", hears(1), hears(2), hears(3))
			}
		})
	}
	if (&Events{}).mayKnow(content.Condition{Kind: "new"}, "nation_a") {
		t.Error("a kind of condition without a decision is no secret")
	}
}

// history20 is the history as version 20 of the snapshot wrote it.
type history20 []record

func (h *history20) State(c *kernel.Coder) {
	kernel.CodeList(c, (*[]record)(h), func(c *kernel.Coder, r *record) {
		c.Text(&r.key)
		kernel.CodeInt(c, &r.times)
		kernel.CodeInt(c, &r.last)
		c.Bool(&r.open)
	})
}

func TestReadsVersion20(t *testing.T) {
	s := newScene(t, entry("e", question))
	s.until(1500)
	old := history20(s.history)
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), &old)
	s.must(err)
	data, err := kernel.EncodeState(loop)
	s.must(err)
	fresh, err := New(s.content)
	s.must(err)
	if _, err := kernel.DecodeOldState(20, data, fresh); err != nil {
		t.Fatal(err)
	}
	s.Events = fresh
	s.wantHeard("from an old snapshot", "e at 1500", "", "")
	if len(s.Questions(s.match, 1)) != 1 {
		t.Error("the question is lost")
	}
}
