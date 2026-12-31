package mcptest

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// This file works out for itself what the tools must say about a view, from the JSON that the protobuf library makes of it. It
// shares no code with internal/mcpserver, so a mistake there does not hide here.

// Seen is what the player of a seat gets from the game itself.
type Seen struct {
	Match string
	View  *pb.ViewSnapshot
	// Report is what the player would read about the time since the tick After.
	Report *pb.AwayReport
	After  uint32
}

// from says where an answer has its parts from: the name in the answer, and the path in the view. A name with a # at the end is
// a list whose order matters.
type from map[string]string

// checks compare all pages of a tool with what the player sees. A new tool that says something about a match needs one, or
// TestEveryToolIsChecked in internal/mcpserver fails.
var checks = map[string]func(Agent, Seen) error{
	"get_nation_overview": checkOverview,
	"get_map_region":      checkRegions,
	"list_units": func(a Agent, s Seen) error {
		tree := s.tree()
		tree["units"] = filter(tree["units"], func(u map[string]any) bool { return u["owner"] == s.View.GetNation() })
		return compare(a, "list_units", s, nil, tree, from{"units": "units"})
	},
	"list_provinces": func(a Agent, s Seen) error {
		return compare(a, "list_provinces", s, nil, s.tree(), from{"provinces": "economy.provinces"})
	},
	"get_market": checkMarket,
	"get_diplomacy": func(a Agent, s Seen) error {
		return compare(a, "get_diplomacy", s, nil, s.tree(), from{
			"congress": "congress", "scoreboard": "scoreboard", "relations": "relations", "treaties": "treaties.treaties", "contracts": "contracts",
			"wars": "warfare.wars", "truces": "warfare.truces", "causes_for_war": "warfare.causes", "pacts": "obligations.pacts",
			"war_notices": "obligations.notices", "calls_to_war": "obligations.calls", "war_points": "peace_talks.points",
			"peace_conferences": "peace_talks.conferences", "embassies": "embassies", "minor_nations": "minor_nations", "vassals": "vassalages.vassals",
			"annexed_nations": "vassalages.annexed", "eliminated": "eliminated",
		})
	},
	"get_events_since": func(a Agent, s Seen) error {
		got, _, err := a.All("get_events_since", map[string]any{"match_id": s.Match, "tick": s.After})
		if err != nil {
			return err
		}
		tree := treeOf(s.Report)
		return same("get_events_since", got, pickFrom(tree, from{
			"from_tick": "from_tick", "to_tick": "to_tick", "others": "others", "events#": "lines", "rest#": "rest",
		}))
	},
}

// Checked returns the names of the tools that Check knows.
func Checked() []string { return slices.Sorted(maps.Keys(checks)) }

// Check calls the tools with these names, or all that say something about a match. It returns an error if an answer is not
// exactly what the player sees.
func Check(a Agent, s Seen, tools ...string) error {
	if len(tools) == 0 {
		tools = Checked()
	}
	var wrong []error
	for _, tool := range tools {
		if err := checks[tool](a, s); err != nil {
			wrong = append(wrong, err)
		}
	}
	return errors.Join(wrong...)
}

func (s Seen) tree() map[string]any { return treeOf(s.View) }

func treeOf(m proto.Message) map[string]any {
	data, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
	if err != nil {
		panic(err)
	}
	tree, err := decode(data)
	if err != nil {
		panic(err)
	}
	return tidy(tree).(map[string]any)
}

// tidy turns the names of enum values into those that agents get, and leaves out those that mean nothing.
func tidy(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for name, field := range v {
			if s, ok := field.(string); ok && enums[s] == nothing {
				delete(v, name)
				continue
			}
			v[name] = tidy(field)
		}
	case []any:
		for i := range v {
			v[i] = tidy(v[i])
		}
	case string:
		if short := enums[v]; short != "" {
			return short
		}
	}
	return value
}

const nothing = "-"

// enums has the short names of all values of enums, by their full ones.
var enums = func() map[string]string {
	names := map[string]string{}
	upper := regexp.MustCompile(`([a-z0-9])([A-Z])`)
	protoregistry.GlobalFiles.RangeFilesByPackage("imperyalismo.v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Enums().Len() {
			e := file.Enums().Get(i)
			prefix := strings.ToUpper(upper.ReplaceAllString(string(e.Name()), "${1}_${2}")) + "_"
			for j := range e.Values().Len() {
				value := e.Values().Get(j)
				names[string(value.Name())] = strings.ToLower(strings.TrimPrefix(string(value.Name()), prefix))
				if value.Number() == 0 {
					names[string(value.Name())] = nothing
				}
			}
		}
		return true
	})
	return names
}()

func pickFrom(tree map[string]any, parts from) map[string]any {
	picked := map[string]any{}
	for name, path := range parts {
		var at any = tree
		for step := range strings.SplitSeq(path, ".") {
			fields, _ := at.(map[string]any)
			at = fields[step]
		}
		if at != nil {
			picked[name] = at
		}
	}
	return picked
}

// compare calls a tool and wants these parts of a tree, and the tick and the nation.
func compare(a Agent, tool string, s Seen, arguments, tree map[string]any, parts from) error {
	got, _, err := a.All(tool, merge(arguments, map[string]any{"match_id": s.Match}))
	if err != nil {
		return err
	}
	want := pickFrom(tree, parts)
	want["tick"], want["nation"] = json.Number(fmt.Sprint(s.View.GetTick())), s.View.GetNation()
	return same(fmt.Sprint(tool, " with ", arguments), got, want)
}

func same(what string, got, want map[string]any) error {
	ordered := map[string]bool{}
	for name, value := range want {
		if short, ok := strings.CutSuffix(name, "#"); ok {
			delete(want, name)
			want[short], ordered[short] = value, true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(merge(got, want))) {
		if g, w := flat(got[name], !ordered[name]), flat(want[name], !ordered[name]); g != w {
			return fmt.Errorf("%s: %s is\n%.2000s\nwant\n%.2000s", what, name, g, w)
		}
	}
	return nil
}

// flat writes a value as text. A list is sorted if the order does not matter, and numbers of 64 bits look like others: the
// protobuf library writes them as text.
func flat(value any, sorted bool) string {
	list, ok := value.([]any)
	if !ok {
		return numbers.ReplaceAllString(text(value), "$1")
	}
	lines := make([]string, len(list))
	for i := range list {
		lines[i] = flat(list[i], false)
	}
	if sorted {
		slices.Sort(lines)
	}
	return strings.Join(lines, "\n")
}

var numbers = regexp.MustCompile(`"(-?[0-9]+)"`)

func filter(list any, wanted func(map[string]any) bool) any {
	entries, _ := list.([]any)
	kept := slices.DeleteFunc(slices.Clone(entries), func(entry any) bool { return !wanted(entry.(map[string]any)) })
	if len(kept) == 0 {
		return nil
	}
	return kept
}

func checkOverview(a Agent, s Seen) error {
	tree := s.tree()
	economy, _ := tree["economy"].(map[string]any)
	provinces, _ := economy["provinces"].([]any)
	brief := make([]any, 0, len(provinces))
	for _, one := range provinces {
		short := map[string]any{}
		for _, name := range []string{"province", "unrest", "unrest_per_hour", "hunger"} {
			if value, ok := one.(map[string]any)[name]; ok {
				short[name] = value
			}
		}
		brief = append(brief, short)
	}
	if len(brief) > 0 {
		tree["brief"] = brief
	}
	economyParts := from{
		"finances": "economy.finances", "governance": "economy.governance", "transport": "economy.transport", "stock": "economy.stock",
		"flows": "economy.flows", "provinces": "brief", "sieges": "sieges", "occupations": "occupations", "blockades": "blockades.blockades",
	}
	for part, parts := range map[string]from{
		"": economyParts, "economy": economyParts,
		"technology":  {"known": "technology.known", "queue#": "technology.queue", "unknown": "technology.unknown", "needed": "technology.needed"},
		"recruitment": {"unit_terms": "economy.unit_terms"},
		"espionage": {
			"spies": "espionage.spies", "missions": "espionage.missions", "recruit_price": "espionage.recruit_price", "most_spies": "espionage.most_spies",
			"reports": "espionage.reports",
		},
		"standing_orders": {"reserves": "standing_orders.reserves", "rules#": "standing_orders.rules"},
		"history":         {"questions": "historical_events.questions", "happened": "historical_events.happened"},
	} {
		arguments := map[string]any{"part": part}
		if part == "" {
			arguments = nil
		}
		if err := compare(a, "get_nation_overview", s, arguments, tree, parts); err != nil {
			return err
		}
	}
	return nil
}

func checkMarket(a Agent, s Seen) error {
	parts := from{
		"offers": "market.offers", "own_offers": "market.own_offers", "cargo": "market.cargo", "partners": "market.partners",
		"prices": "market.prices", "raids": "market.raids",
	}
	if err := compare(a, "get_market", s, nil, s.tree(), parts); err != nil {
		return err
	}
	good := "grain"
	for _, offer := range s.View.GetMarket().GetOffers() {
		if offer.GetGood() != "" {
			good = offer.GetGood()
		}
	}
	tree := s.tree()
	if m, _ := tree["market"].(map[string]any); m != nil {
		for _, name := range []string{"offers", "own_offers", "cargo", "prices", "raids"} {
			m[name] = filter(m[name], func(e map[string]any) bool { return e["good"] == good })
		}
	}
	return compare(a, "get_market", s, map[string]any{"good": good}, tree, parts)
}

const width, height = 360, 150

// Regions are the arguments of get_map_region that Check tries, for a view: around a town, around the world, at a corner, the
// largest one and one hex.
func Regions(view *pb.ViewSnapshot) []map[string]any {
	column, row := 180, 70
	if towns := view.GetTowns(); len(towns) > 0 {
		column, row = int(towns[0].GetColumn()), int(towns[0].GetRow())
	}
	return []map[string]any{
		{"column": max(0, column-10), "row": max(0, row-7)},
		{"column": 345, "row": max(0, row-15), "width": 40, "height": 30},
		{"column": 0, "row": 149, "width": 1, "height": 30},
		{"column": column, "row": row, "width": 1, "height": 1},
	}
}

type hex struct{ column, row int }

func checkRegions(a Agent, s Seen) error {
	for _, region := range Regions(s.View) {
		if err := checkRegion(a, s, region); err != nil {
			return err
		}
	}
	return checkProvince(a, s)
}

// checkRegion compares hex by hex, because runs may be cut in any way.
func checkRegion(a Agent, s Seen, region map[string]any) error {
	size := func(name string, usual int) int {
		if n, ok := region[name].(int); ok {
			return n
		}
		return usual
	}
	inside := map[hex]bool{}
	for r := region["row"].(int); r < min(height, region["row"].(int)+size("height", 15)); r++ {
		for c := range size("width", 20) {
			inside[hex{(region["column"].(int) + c) % width, r}] = true
		}
	}
	return checkArea(a, s, region, inside)
}

func checkArea(a Agent, s Seen, region map[string]any, inside map[hex]bool) error {
	what := fmt.Sprint("get_map_region with ", region)
	got, _, err := a.All("get_map_region", merge(region, map[string]any{"match_id": s.Match}))
	if err != nil {
		return err
	}
	tree := s.tree()
	at := func(e map[string]any) hex { return hex{number(e["column"]), number(e["row"])} }
	for _, list := range []string{"towns", "units", "last_seen_units"} {
		tree[list] = filter(tree[list], func(e map[string]any) bool { return inside[at(e)] })
	}
	gotHexes, twice := hexes(got["hexes"], nil)
	wantHexes, _ := hexes(tree["hexes"], inside)
	if twice {
		return fmt.Errorf("%s: a hex is there twice", what)
	}
	if g, w := text(gotHexes), text(wantHexes); g != w {
		return fmt.Errorf("%s: the hexes are\n%.2000s\nwant\n%.2000s", what, g, w)
	}
	delete(got, "hexes")
	want := pickFrom(tree, from{"towns": "towns", "units": "units", "last_seen_units": "last_seen_units"})
	want["tick"], want["nation"] = json.Number(fmt.Sprint(s.View.GetTick())), s.View.GetNation()
	return same(what, got, want)
}

func number(value any) int {
	n, _ := value.(json.Number)
	i, _ := n.Int64() // 0 is left out.
	return int(i)
}

// hexes returns what runs say of each hex, or of each one of those inside.
func hexes(runs any, inside map[hex]bool) (all map[string]string, twice bool) {
	all = map[string]string{}
	list, _ := runs.([]any)
	for _, one := range list {
		run := one.(map[string]any)
		column, row := number(run["column"]), number(run["row"])
		terrain, _ := run["terrain"].([]any)
		rest := merge(run, nil)
		delete(rest, "terrain")
		delete(rest, "column")
		delete(rest, "row")
		for i := range terrain {
			if inside != nil && !inside[hex{column + i, row}] {
				continue
			}
			name := fmt.Sprintf("%d,%d", column+i, row)
			twice = twice || all[name] != ""
			all[name] = fmt.Sprint(terrain[i], " ", text(rest))
		}
	}
	return all, twice
}

// checkProvince asks for the region around a province: that of the first run with one.
func checkProvince(a Agent, s Seen) error {
	const wide, high = 9, 5
	i := slices.IndexFunc(s.View.GetHexes(), func(r *pb.HexRun) bool { return r.GetProvince() != "" })
	if i < 0 {
		return nil
	}
	province := s.View.GetHexes()[i].GetProvince()
	middle := hex{-1, 0}
	town := false
	for _, run := range s.View.GetHexes() {
		if run.GetProvince() != province {
			continue
		}
		if middle.column < 0 {
			middle = hex{int(run.GetColumn()), int(run.GetRow())}
		}
		for c := range run.GetTerrain() {
			at := hex{int(run.GetColumn()) + c, int(run.GetRow())}
			if !town && slices.ContainsFunc(s.View.GetTowns(), func(t *pb.Town) bool { return at == hex{int(t.GetColumn()), int(t.GetRow())} }) {
				middle, town = at, true
			}
		}
	}
	top := min(max(middle.row-high/2, 0), height-high)
	inside := map[hex]bool{}
	for r := range high {
		for c := range wide {
			inside[hex{(middle.column - wide/2 + c + width) % width, top + r}] = true
		}
	}
	return checkArea(a, s, map[string]any{"province": province, "width": wide, "height": high}, inside)
}
