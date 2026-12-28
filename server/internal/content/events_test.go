package content

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// eventFiles returns content with two nations, a town, a sea, a ship and one event, whose lines the tests
// replace.
func eventFiles(event string) fstest.MapFS {
	return files(
		"map/a.yaml", `
- {key: home, name: H, sources: [A], type: land, culture: c, town: {name: T, row: 1, col: 1}, tiles: [{row: 1, col: 1, terrain: p}]}
- {key: lake, name: L, sources: [A], type: sea, tiles: [{row: 1, col: 2, terrain: c}]}
`,
		"nations/a.yaml", `
- {key: one, name: O, sources: [A], culture: c, leaning: {kind: trade, reason: R, sources: [B]}}
- {key: two, name: T, sources: [A], culture: c, leaning: {kind: trade, reason: R, sources: [B]}}
- {key: three, name: T, sources: [A], culture: c, leaning: {kind: trade, reason: R, sources: [B]}}
`,
		"units/a.yaml", "- {key: guard, name: G}\n- {key: ship, name: S}\n",
		"balance/a.yaml", "- {key: relation_gift, value: 1}\n",
		"events/a.yaml", event,
	)
}

const baseEvent = `- key: e
  name: E
  sources: [A]
  text: T
  window: {from: 1500, to: 1501}
  actors: [one, two]
  effects: [{kind: transfer_money, nation: one, other: two, money: 1}]
`

func TestEventRules(t *testing.T) {
	mustLoad(t, eventFiles(baseEvent))
	choices := "  choices: [{key: a, name: A}, {key: b, name: B}]\n"
	kinds := "must be one of event_happened, owns_province, relation_at_least, reputation_at_least, stock_at_least, treasury_at_least"
	for name, tt := range map[string]struct {
		change [2]string // Text in baseEvent and what replaces it. An empty first part appends.
		want   []string
	}{
		"window too early":      {[2]string{"from: 1500", "from: 1499"}, []string{"5: window.from: must be 1500 or later"}},
		"window in reverse":     {[2]string{"to: 1501", "to: 1499"}, []string{"5: window.to: must not be before from"}},
		"unknown actor":         {[2]string{"two]", "two, four]"}, []string{`6: actors[2]: no entry "four" in nations`}},
		"actor twice":           {[2]string{"two]", "two, one]"}, []string{`6: actors[2]: "one" is listed more than once`}},
		"does nothing":          {[2]string{"  effects: [{kind: transfer_money, nation: one, other: two, money: 1}]\n", ""}, []string{"1: an event needs effects or choices"}},
		"negative times":        {[2]string{"", "  times: -1\n"}, []string{"8: times: must be from 1 to 100"}},
		"too often":             {[2]string{"", "  times: 101\n"}, []string{"8: times: must be from 1 to 100"}},
		"repeats without pause": {[2]string{"", "  times: 2\n"}, []string{"8: times: an event that repeats needs every_years above 0"}},
		"pause without repeats": {[2]string{"", "  every_years: 2\n"}, []string{"8: every_years: only allowed if times is above 1"}},
		"default alone":         {[2]string{"", "  default: a\n"}, []string{"8: default: only allowed with choices"}},
		"timeout alone":         {[2]string{"", "  timeout_hours: 1\n"}, []string{"8: timeout_hours: only allowed with choices"}},
		"no default or timeout": {[2]string{"", choices}, []string{
			"1: default: must be the key of one of the choices", "1: timeout_hours: must be from 1 to 168",
		}},
		"timeout too long": {[2]string{"", choices + "  default: a\n  timeout_hours: 169\n"}, []string{"10: timeout_hours: must be from 1 to 168"}},
		"unknown default":  {[2]string{"", choices + "  default: c\n  timeout_hours: 1\n"}, []string{"9: default: must be the key of one of the choices"}},
		"one choice":       {[2]string{"", "  choices: [{key: a, name: A}]\n  default: a\n  timeout_hours: 1\n"}, []string{"8: choices: must have at least two, or none"}},
		"bad choices": {[2]string{"", "  choices: [{key: A, name: A}, {key: b, name: B}, {key: b, name: B}]\n  default: b\n  timeout_hours: 1\n"}, []string{
			`8: choices: bad key "A"`, `8: choices: key "b" is given more than once`,
		}},
		"outsider in a choice": {[2]string{"", "  choices: [{key: a, name: A}, {key: b, name: B, effects: [{kind: transfer_money, nation: three, other: two, money: 1}]}]\n  default: b\n  timeout_hours: 1\n"}, []string{
			`8: choices: choices[1].effects[0]: "three" is not one of the actors`,
		}},
		"outsider in an effect":     {[2]string{"other: two", "other: three"}, []string{`7: effects: effects[0]: "three" is not one of the actors`}},
		"outsider in a condition":   {[2]string{"", "  conditions: [{kind: reputation_at_least, nation: three}]\n"}, []string{`8: conditions: conditions[0]: "three" is not one of the actors`}},
		"waits for itself":          {[2]string{"", "  conditions: [{kind: event_happened, event: e}]\n"}, []string{"8: conditions: the event waits for itself"}},
		"unknown event":             {[2]string{"", "  conditions: [{kind: event_happened, event: f}]\n"}, []string{`8: conditions[0].event: no entry "f" in events`}},
		"unknown condition":         {[2]string{"", "  conditions: [{kind: weather, nation: one}]\n"}, []string{"8: conditions[0].kind: " + kinds}},
		"condition lacks a field":   {[2]string{"", "  conditions: [{kind: owns_province, nation: one}]\n"}, []string{"8: conditions[0].kind: owns_province needs province"}},
		"condition with too much":   {[2]string{"", "  conditions: [{kind: reputation_at_least, nation: one, money: 1}]\n"}, []string{"8: conditions[0].money: not allowed for the kind reputation_at_least"}},
		"negative money":            {[2]string{"", "  conditions: [{kind: treasury_at_least, nation: one, money: -1}]\n"}, []string{"8: conditions[0].money: must not be negative"}},
		"relation with itself":      {[2]string{"", "  conditions: [{kind: relation_at_least, nation: one, other: one}]\n"}, []string{"8: conditions[0].other: must be another nation"}},
		"condition on a sea":        {[2]string{"", "  conditions: [{kind: owns_province, nation: one, province: lake}]\n"}, []string{`1: conditions[0]: "lake" is a sea zone`}},
		"unknown effect":            {[2]string{"kind: transfer_money", "kind: earthquake"}, []string{"7: effects[0].kind: must be one of lose_good, relation, transfer_good, transfer_money, units"}},
		"effect lacks a field":      {[2]string{", other: two", ""}, []string{"7: effects[0].kind: transfer_money needs other"}},
		"negative payment":          {[2]string{"money: 1", "money: -1"}, []string{"7: effects[0].money: must not be negative"}},
		"payment to itself":         {[2]string{"other: two", "other: one"}, []string{"7: effects[0].other: must be another nation"}},
		"too many units":            {[2]string{"transfer_money, nation: one, other: two, money: 1", "units, nation: one, unit: guard, province: home, count: 21"}, []string{"7: effects[0].count: must be from 1 to 20"}},
		"units at sea":              {[2]string{"transfer_money, nation: one, other: two, money: 1", "units, nation: one, unit: guard, province: lake, count: 1"}, []string{`1: effects[0]: "lake" is a sea zone`}},
		"unknown cause":             {[2]string{"transfer_money, nation: one, other: two, money: 1", "relation, nation: one, other: two, cause: magic"}, []string{`1: effects[0]: "magic" is not a cause, because the balance has no "relation_magic"`}},
		"unknown cause in a choice": {[2]string{"", "  choices: [{key: a, name: A, effects: [{kind: relation, nation: one, other: two, cause: magic}]}, {key: b, name: B}]\n  default: b\n  timeout_hours: 1\n"}, []string{`1: choices[0].effects[0]: "magic" is not a cause, because the balance has no "relation_magic"`}},
	} {
		t.Run(name, func(t *testing.T) {
			event := baseEvent + tt.change[1]
			if tt.change[0] != "" {
				event = strings.Replace(baseEvent, tt.change[0], tt.change[1], 1)
			}
			var want []string
			for _, w := range tt.want {
				want = append(want, "events/a.yaml:"+w)
			}
			wantProblems(t, eventFiles(event), want...)
		})
	}
}

func TestLoseTooMuch(t *testing.T) {
	event := "- {kind: lose_good, nation: one, good: wood, percent: 101}"
	fsys := eventFiles(strings.Replace(baseEvent, "[{kind: transfer_money, nation: one, other: two, money: 1}]", "\n    "+event, 1))
	fsys["goods/a.yaml"] = &fstest.MapFile{Data: []byte("- {key: wood, name: W, tier: raw}\n")}
	fsys["buildings/a.yaml"] = &fstest.MapFile{Data: []byte(
		"- {key: camp, name: C, cost: {money: 1}, build_time: 1, extracts: [{good: wood, amount: 1, labour: 1}]}\n")}
	wantProblems(t, fsys, "events/a.yaml:8: effects[0].percent: must be from 1 to 100")
}

func TestShipsDoNotStartInTowns(t *testing.T) {
	event := strings.Replace(baseEvent, "transfer_money, nation: one, other: two, money: 1", "units, nation: one, unit: ship, province: home, count: 1", 1)
	fsys := eventFiles(event)
	fsys["units/b.yaml"] = &fstest.MapFile{Data: []byte("- {key: galley, name: G, class: navy, cost: {money: 1}, population: 1, " +
		"recruit_time: 1, upkeep: 1, food: 1, speed: 1, vision: 1, strength: 1}\n")}
	fsys["balance/b.yaml"] = &fstest.MapFile{Data: []byte("- {key: matchup_navy_navy, value: 101}\n")}
	mustLoad(t, fsys)
	fsys["events/a.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(event, "unit: ship", "unit: galley", 1))}
	wantProblems(t, fsys, `events/a.yaml:1: effects[0]: "galley" is a ship, which cannot start in a town`)
}

func TestLoadedEvent(t *testing.T) {
	set := mustLoad(t, eventFiles(baseEvent+"  choices: [{key: a, name: A}, {key: b, name: B}]\n  default: b\n  timeout_hours: 3\n"))
	got, _ := set.Events.Get("e")
	want := Event{
		Header: Header{"e", "E"}, Historical: Historical{Sources: []string{"A"}}, Text: "T",
		Window: Years{1500, 1501}, Actors: []NationRef{"one", "two"},
		Effects: []Effect{{Kind: EffectTransferMoney, Nation: "one", Other: "two", Money: 1}},
		Choices: []Choice{{Key: "a", Name: "A"}, {Key: "b", Name: "B"}}, Default: "b", TimeoutHours: 3,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("event = %+v\nwant %+v", got, want)
	}
	if c, ok := got.Choice("b"); !ok || c.Name != "B" {
		t.Errorf("Choice(b) = %+v, %v", c, ok)
	}
	if _, ok := got.Choice("c"); ok {
		t.Error("found a choice that does not exist")
	}
}
