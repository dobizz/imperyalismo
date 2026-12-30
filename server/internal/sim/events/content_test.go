package events

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// These tests are about the events in content/events, with the real map and numbers. How the engine works is in events_test.go.

// realContent loads the game data once. Nothing changes a set, so tests can share it.
var realContent = sync.OnceValues(func() (*content.Set, error) { return content.Load(os.DirFS("../../../../content")) })

// startMoney and startGoods are what each nation has of money and of every good in a scene with the real events.
const (
	startMoney = 1_000_000
	startGoods = 100_000
)

const minute = kernel.Tick(kernel.Economy)

// eventCase says what an event of content/events does. Every event needs one.
type eventCase struct {
	// prepare makes the conditions hold that do not hold when a match of only the actors starts. It can be nil.
	prepare func(*scene)
	// prevent has something for each condition that makes it fail, by name. That an event needs its actors and its years is
	// tested for all of them, so an event without conditions has nothing here.
	prevent map[string]func(*scene)
	// atOnce is what changes when the event happens, as [scene.changes] writes it.
	atOnce string
	// choices has what each choice changes after that.
	choices map[string]string
}

var eventCases = map[string]eventCase{
	"portuguese_voyages_to_india": {
		prevent: map[string]func(*scene){"Lisbon is lost": owner("mamluk_sultanate", "lisbon")},
		choices: map[string]string{
			"send_warships":  "mamluk_sultanate spices -5000, portugal spices +5000, portugal-mamluk_sultanate -25",
			"trade_in_peace": "mamluk_sultanate money +50000, portugal money -50000, portugal-mamluk_sultanate +10",
		},
	},
	"fall_of_malacca": {
		prevent: map[string]func(*scene){"China holds Malacca": owner("ming_china", "malacca")},
		atOnce:  "ming_china spices -10000, portugal spices -10000",
		choices: map[string]string{
			"rule_the_strait": "ming_china spices -5000, portugal spices +5000, portugal-ming_china -25",
			"trade_as_guests": "ming_china money +50000, portugal money -50000, portugal-ming_china +10",
		},
	},
	"protestant_reformation": {
		choices: map[string]string{
			"enforce_one_confession": "austria grain -15000, austria-castile_and_aragon +10",
			"allow_both":             "austria-castile_and_aragon -25",
		},
	},
	"fall_of_tenochtitlan": {
		prevent: map[string]func(*scene){
			"Tenochtitlan is lost": owner("castile_and_aragon", "tenochtitlan"),
			"they are friends":     relation(diplomacy.Alliance, "aztec_triple_alliance", "castile_and_aragon"),
		},
		atOnce: "aztec_triple_alliance grain -20000",
		choices: map[string]string{
			"drive_them_out": "aztec_triple_alliance archers +3, aztec_triple_alliance-castile_and_aragon -25",
			"win_time":       "aztec_triple_alliance money -100000, castile_and_aragon money +100000, aztec_triple_alliance-castile_and_aragon +10",
		},
	},
	"magellan_elcano_voyage": {
		choices: map[string]string{
			"press_the_claim": "castile_and_aragon spices +10000, portugal spices -10000, castile_and_aragon-portugal -25",
			"sell_the_claim":  "castile_and_aragon money +100000, portugal money -100000, castile_and_aragon-portugal +10",
		},
	},
	"silver_of_potosi": {
		prepare: owner("castile_and_aragon", "porco"),
		prevent: map[string]func(*scene){"the Incas hold the mountain": owner("inca_empire", "porco")},
		atOnce:  "castile_and_aragon clothing -10000",
		choices: map[string]string{
			"force_labour":     "castile_and_aragon grain -20000, castile_and_aragon-inca_empire -25",
			"pay_free_workers": "castile_and_aragon money -100000, inca_empire money +100000, castile_and_aragon-inca_empire +10",
		},
	},
	"manila_galleons": {
		prepare: owner("castile_and_aragon", "maynila"),
		prevent: map[string]func(*scene){
			"Manila is not Spanish": owner("ming_china", "maynila"),
			"they are on bad terms": relation(diplomacy.CauseEmbargo, "ming_china", "castile_and_aragon"),
			"Castile lacks silver":  spend("castile_and_aragon", "silver", startGoods-999),
			"China lacks silk":      spend("ming_china", "silk", startGoods-7999),
		},
		atOnce: "castile_and_aragon silk +8000, castile_and_aragon silver -1000, ming_china silk -8000, ming_china silver +1000, " +
			"castile_and_aragon-ming_china +1",
	},
	"battle_of_lepanto": {
		prepare: relation(diplomacy.CauseEmbargo, "ottoman_empire", "venice"),
		prevent: map[string]func(*scene){"they are on good terms": relation(diplomacy.Alliance, "venice", "ottoman_empire")},
		atOnce:  "castile_and_aragon timber -10000, ottoman_empire timber -20000, venice timber -10000",
		choices: map[string]string{
			"stay_with_the_league": "venice reputation +5, venice timber -9000, venice-castile_and_aragon +30, venice-ottoman_empire -25",
			"buy_a_peace": "ottoman_empire money +100000, venice money -100000, venice reputation -15, " +
				"venice-castile_and_aragon -50, venice-ottoman_empire +20",
		},
	},
	"imjin_war": {
		prevent: map[string]func(*scene){
			"Hanseong is lost": owner("japan", "hanseong"),
			"they are friends": relation(diplomacy.Alliance, "japan", "joseon_korea"),
		},
		atOnce: "japan grain -10000, joseon_korea grain -20000, joseon_korea-japan -25",
		choices: map[string]string{
			"call_on_the_ming": "joseon_korea grain -10000, ming_china grain +10000, ming_china reputation +5, " +
				"japan-ming_china -25, joseon_korea-ming_china +30",
			"raise_righteous_armies": "joseon_korea archers +3",
		},
	},
	"chartered_companies": {
		choices: map[string]string{
			"charter_a_company": "england spices +5000, portugal spices -5000, england-portugal -25",
			"respect_the_claim": "england-portugal +10",
		},
	},
	"thirty_years_war": {
		prevent: map[string]func(*scene){"they are friends": relation(diplomacy.Alliance, "denmark", "austria")},
		atOnce:  "austria grain -15000, denmark grain -10000",
		choices: map[string]string{
			"crush_the_revolt": "austria pikemen +2, austria-denmark -25",
			"keep_the_promise": "austria-denmark +10",
		},
	},
	"ming_qing_transition": {
		prevent: map[string]func(*scene){"the treasury is full": func(s *scene) { s.give(s.id("ming_china"), economy.Money, 1_000_000) }},
		atOnce:  "ming_china grain -15000",
		choices: map[string]string{
			"open_the_granaries": "ming_china grain -8500",
			"raise_troops":       "ming_china pikemen +2, ming_china silk -25000",
		},
	},
	"peace_of_westphalia": {
		prepare: func(s *scene) { s.history = []record{{key: "thirty_years_war", times: 1}} },
		prevent: map[string]func(*scene){"there was no war": func(s *scene) { s.history = nil }},
		choices: map[string]string{
			"sign_the_peace": "austria money -50000, france money +50000, austria-france +20",
			"fight_on":       "austria grain -10000, france grain -10000, austria-france -25",
		},
	},
	"seven_years_war": {
		prevent: map[string]func(*scene){"they are on bad terms": relation(diplomacy.CauseEmbargo, "austria", "france")},
		choices: map[string]string{
			"stand_by_austria": "austria money +100000, france money -100000, france reputation +5, france-austria +30, france-england -25",
			"stay_out":         "france reputation -15, france-austria -50",
		},
	},
	"american_revolution": {
		prepare: owner("england", "werowocomoco"),
		prevent: map[string]func(*scene){"England rules no such colony": owner("france", "werowocomoco")},
		choices: map[string]string{
			"send_an_army":    "england arms -20000, england grain -15000, england-france -25",
			"grant_self_rule": "england tobacco -25000",
		},
	},
	"french_revolution": {
		prevent: map[string]func(*scene){"the treasury is full": func(s *scene) { s.give(s.id("france"), economy.Money, 1_000_000) }},
		atOnce:  "france grain -20000",
		choices: map[string]string{
			"share_power":     "",
			"call_the_troops": "france arms -25000, france gunpowder -25000",
		},
	},
	"haitian_revolution": {
		prepare: owner("france", "xaragua"),
		prevent: map[string]func(*scene){"France rules no part of the island": owner("", "xaragua")},
		choices: map[string]string{
			"accept_freedom": "france coffee -20000, france sugar -20000",
			"send_an_army":   "france arms -25000, france coffee -25000, france grain -15000, france sugar -25000",
		},
	},
}

// owner gives a province to a nation, or to nobody.
func owner(nation, province string) func(*scene) {
	return func(s *scene) {
		s.Helper()
		for p := range s.match.World.Provinces() {
			if p.Key == province {
				var to world.NationID
				if nation != "" {
					to = s.id(nation)
				}
				s.setOwner(p.Owner, to, province)
				return
			}
		}
		s.Fatalf("no province %s", province)
	}
}

// spend takes some of a good from a nation.
func spend(nation, good string, amount kernel.Quantity) func(*scene) {
	return func(s *scene) {
		s.Helper()
		s.must(s.match.Ledger.Move(economy.Transfer{
			From: economy.NationAccount(s.id(nation)), To: economy.Outside, Asset: economy.Asset(good), Amount: amount, Reason: economy.Loss,
		}))
	}
}

// relation records a cause between two nations.
func relation(cause diplomacy.Cause, actor, other string) func(*scene) {
	return func(s *scene) {
		s.Helper()
		s.must(s.match.Relations.Record(cause, s.id(actor), s.id(other)))
	}
}

func (s *scene) id(nation string) world.NationID {
	s.Helper()
	id, ok := nationByKey(s.match, content.NationRef(nation))
	if !ok {
		s.Fatalf("%s is not in the match", nation)
	}
	return id
}

// newRealScene starts a match of the nations with the real content. It is the last minute before the year begins.
func newRealScene(t *testing.T, year int64, nations []string) *scene {
	t.Helper()
	set, err := realContent()
	if err != nil {
		t.Fatal(err)
	}
	s := &scene{T: t}
	s.Events, err = New(set)
	s.must(err)
	s.match.World, err = world.New(set, nations)
	s.must(err)
	s.match.AddUnit = s.match.World.AddUnit
	s.match.Calendar, err = calendar.New(1)
	s.must(err)
	s.match.Ledger = economy.NewLedger(set)
	var ids []world.NationID
	for _, key := range nations {
		id := s.id(key)
		ids = append(ids, id)
		s.give(id, economy.Money, startMoney)
		for good := range set.Goods.All() {
			s.give(id, economy.Asset(good), startGoods)
		}
	}
	slices.Sort(ids)
	s.match.Relations, err = diplomacy.NewRelations(set, ids)
	s.must(err)
	begins := kernel.Tick(year-content.FirstYear) * s.match.Calendar.YearLength()
	s.tick = (begins+minute-1)/minute*minute - minute
	return s
}

// record is everything that an event can change, by name.
func (s *scene) record(nations []string) map[string]int64 {
	all := map[string]int64{}
	for i, key := range nations {
		id := s.id(key)
		all[key+" money"] = int64(s.held(id, economy.Money))
		for good := range s.match.World.Content().Goods.All() {
			all[key+" "+good] = int64(s.held(id, economy.Asset(good)))
		}
		all[key+" reputation"], _ = s.match.Relations.Reputation(id)
		for _, other := range nations[i+1:] {
			all["~"+key+"-"+other], _ = s.match.Relations.Relation(id, s.id(other)) // The ~ sorts relations last.
		}
		for u := range s.match.World.Units() {
			if u.Owner == id {
				all[key+" "+u.Type]++
			}
		}
	}
	return all
}

// changes writes the difference between two records.
func changes(before, after map[string]int64) string {
	var list []string
	for _, name := range slices.Sorted(maps.Keys(after)) {
		if d := after[name] - before[name]; d != 0 {
			list = append(list, fmt.Sprintf("%s %+d", strings.TrimPrefix(name, "~"), d))
		}
	}
	return strings.Join(list, ", ")
}

func actorsOf(e content.Event) []string {
	var keys []string
	for _, a := range e.Actors {
		keys = append(keys, string(a))
	}
	return keys
}

// This is the check of task P9-04: a test triggers each event and one prevents it. An event without a case fails.
func TestEveryEventOfTheContent(t *testing.T) {
	t.Parallel()
	set, err := realContent()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(eventCases)), slices.Sorted(maps.Keys(maps.Collect(set.Events.All()))); !slices.Equal(got, want) {
		t.Fatalf("there are cases for %v\nand events %v", got, want)
	}
	for key, event := range set.Events.All() {
		tt := eventCases[key]
		nations := actorsOf(event)
		// start is a match in which the event happens in the next minute.
		start := func(t *testing.T, year int64, nations []string) *scene {
			t.Helper()
			s := newRealScene(t, year, nations)
			if tt.prepare != nil && !slices.ContainsFunc(actorsOf(event), func(key string) bool { return !slices.Contains(nations, key) }) {
				tt.prepare(s)
			}
			return s
		}
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			for _, year := range []int64{event.Window.From, event.Window.To} {
				s := start(t, year, nations)
				before := s.record(nations)
				s.until(s.tick + minute)
				if s.times(key) != 1 {
					t.Fatalf("it does not happen in %d", year)
				}
				if got := changes(before, s.record(nations)); got != tt.atOnce {
					t.Errorf("at once: %s\nwant     %s", got, tt.atOnce)
				}
			}
			t.Run("prevented", func(t *testing.T) { testPrevented(t, event, tt, start) })
			t.Run("choices", func(t *testing.T) { testChoices(t, event, tt, start) })
		})
	}
}

type starter = func(t *testing.T, year int64, nations []string) *scene

func testPrevented(t *testing.T, event content.Event, tt eventCase, start starter) {
	nations := actorsOf(event)
	never := func(name string, s *scene) {
		t.Helper()
		s.until(s.tick + minute)
		if s.times(event.Key) != 0 {
			t.Errorf("it happens although %s", name)
		}
	}
	never("its years are over", start(t, event.Window.To+1, nations))
	if event.Window.From > content.FirstYear {
		s := start(t, event.Window.From, nations)
		s.tick -= minute
		never("its years have not begun", s)
	}
	for i, missing := range nations {
		// Another nation takes the seat, since a match has somebody to play against.
		others := append(slices.Delete(slices.Clone(nations), i, i+1), "kongo")
		never(missing+" is not in the match", start(t, event.Window.From, others))
		s := start(t, event.Window.From, append(slices.Clone(nations), "kongo"))
		s.setOwner(s.id(missing), s.id("kongo"))
		never(missing+" has no land", s)
	}
	if len(tt.prevent) != len(event.Conditions) {
		t.Errorf("%d conditions, but %d cases that prevent it", len(event.Conditions), len(tt.prevent))
	}
	for name, spoil := range tt.prevent {
		s := start(t, event.Window.From, nations)
		spoil(s)
		never(name, s)
	}
}

func testChoices(t *testing.T, event content.Event, tt eventCase, start starter) {
	nations := actorsOf(event)
	if len(tt.choices) != len(event.Choices) {
		t.Errorf("%d choices, but %d cases", len(event.Choices), len(tt.choices))
	}
	happened := func() (*scene, map[string]int64) {
		s := start(t, event.Window.From, nations)
		s.until(s.tick + minute)
		return s, s.record(nations)
	}
	for _, choice := range event.Choices {
		s, before := happened()
		s.must(s.Choose(s.match, s.tick, s.id(nations[0]), event.Key, choice.Key))
		s.must(s.match.Ledger.Check())
		if got := changes(before, s.record(nations)); got != tt.choices[choice.Key] {
			t.Errorf("%s: %s\nwant %s", choice.Key, got, tt.choices[choice.Key])
		}
		if len(event.Actors) > 1 {
			s, _ := happened()
			if err := s.Choose(s.match, s.tick, s.id(nations[1]), event.Key, choice.Key); err == nil {
				t.Errorf("%s chooses for %s", nations[1], nations[0])
			}
		}
	}
	if len(event.Choices) > 0 {
		s, before := happened()
		s.must(s.Run(s.match, s.tick+timeout(event)))
		if got := changes(before, s.record(nations)); got != tt.choices[event.Default] {
			t.Errorf("without an answer: %s\nwant %s", got, tt.choices[event.Default])
		}
	}
}

// The galleons are the only event that comes back.
func TestGalleonsSailAgain(t *testing.T) {
	t.Parallel()
	s := newRealScene(t, 1565, []string{"castile_and_aragon", "ming_china"})
	owner("castile_and_aragon", "maynila")(s)
	for i := range int64(5) {
		year := s.match.Calendar.YearLength()
		s.until(kernel.Tick(65+50*i)*year - 1)
		if s.times("manila_galleons") != i {
			t.Errorf("%d voyages before voyage %d", s.times("manila_galleons"), i+1)
		}
		s.until(kernel.Tick(66+50*i) * year)
		if s.times("manila_galleons") != i+1 {
			t.Errorf("%d voyages after voyage %d", s.times("manila_galleons"), i+1)
		}
	}
	s.until(kernel.Tick(310) * s.match.Calendar.YearLength())
	if s.times("manila_galleons") != 5 {
		t.Errorf("%d voyages in all", s.times("manila_galleons"))
	}
}

// The peace needs the war before it, in a match that plays both.
func TestWestphaliaFollowsTheWar(t *testing.T) {
	t.Parallel()
	for nation, want := range map[string]int64{"denmark": 1, "kongo": 0} { // Without Denmark there is no war.
		s := newRealScene(t, 1618, []string{"austria", "france", nation})
		s.until(kernel.Tick(149) * s.match.Calendar.YearLength())
		if s.times("thirty_years_war") != want || s.times("peace_of_westphalia") != want {
			t.Errorf("with %s: %d wars and %d peaces, want %d", nation, s.times("thirty_years_war"), s.times("peace_of_westphalia"), want)
		}
	}
}

// These actors never hear of an event, because a condition of it is none of their business. A new event can add to the list. That
// is no mistake, but its author should know that this nation sees only the effects.
func TestActorsThatNeverHear(t *testing.T) {
	set, err := realContent()
	if err != nil {
		t.Fatal(err)
	}
	var never []string
	for key, event := range set.Events.All() {
		// As if every event had happened and touched everybody.
		e := &Events{content: set}
		for other, x := range set.Events.All() {
			touched := make([]kernel.Tick, len(x.Actors))
			for i := range touched {
				touched[i] = 1
			}
			e.history = append(e.history, record{key: other, times: 1, touched: touched})
		}
		i, _ := slices.BinarySearchFunc(e.history, key, record.compareKey)
		for at, actor := range event.Actors {
			if !e.knows(&e.history[i], event, at) {
				never = append(never, key+" "+string(actor))
			}
		}
	}
	want := []string{
		"battle_of_lepanto castile_and_aragon", "imjin_war ming_china", "manila_galleons ming_china",
		"peace_of_westphalia france", "seven_years_war england",
	}
	if !slices.Equal(never, want) {
		t.Errorf("got  %q\nwant %q", never, want)
	}
}
