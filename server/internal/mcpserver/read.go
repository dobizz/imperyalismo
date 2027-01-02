package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// The read tools show a player's own view of a match and nothing else. Each one gets the whole view from Views, leaves out what
// it is not about, and turns the rest into JSON. So none of them decides what a player may see: that was done in sim/vision,
// before anything here has the view. See "Read tools" in docs/design/mcp-server.md.

const (
	// mapWidth and mapHeight are the size of the map in hexes. The map goes round the world from west to east.
	mapWidth, mapHeight = 360, 150
	// mostWidth and mostHeight are the largest region of a call, and usualWidth and usualHeight the one that it gets unless it asks.
	mostWidth, mostHeight   = 40, 30
	usualWidth, usualHeight = 20, 15
)

var (
	// ErrNotRunning reports a match that this server does not run now.
	ErrNotRunning = errors.New("the match does not run here")
	// ErrNoSeat reports a seat that the player does not have any more, or whose game is over.
	ErrNoSeat = errors.New("the player has no such seat in the match")
)

// Seat is a seat of a player in a match.
type Seat struct {
	Match store.MatchID
	User  store.UserID
	No    int
}

// Views has what the player of a seat may know of a running match. Both methods return ErrNotRunning and ErrNoSeat.
type Views interface {
	// View returns the view of a seat after the last tick, as the browser of the player gets it with a new connection. It must
	// come from sim/vision, and asking must not count as a visit of the player. Nobody may change it.
	View(ctx context.Context, at Seat) (*pb.ViewSnapshot, error)
	// Report returns what the player could read about the time after a tick, from the journal of the nation in sim/vision.
	Report(ctx context.Context, at Seat, after uint32) (*pb.AwayReport, error)
}

// notRunning says no more than the list of matches does.
const notRunning = problem("The match is not running now. The tool list_matches has its status.")

// viewProblem turns the errors of Views into what the agent may read.
func viewProblem(err error) error {
	switch {
	case errors.Is(err, ErrNotRunning):
		return notRunning
	case errors.Is(err, ErrNoSeat):
		return noGrant
	}
	return err
}

// part is a piece of a message that a tool returns.
type part struct {
	// path leads to it from the message, by field names with dots between them.
	path string
	// key has the names of the fields that tell the entries of a list apart, by which they are sorted. A list of texts has none.
	// inOrder keeps the order of the list, where that means something.
	key string
	// name is what the answer calls it, or empty for the last name of the path.
	name string
	// only has the names of the fields that an entry keeps, or nothing for all.
	only string
}

const inOrder = "#"

func (p part) title() string {
	if p.name != "" {
		return p.name
	}
	return p.path[strings.LastIndex(p.path, ".")+1:]
}

// fields returns the fields on the path from a message.
func (p part) fields(d protoreflect.MessageDescriptor) (path []protoreflect.FieldDescriptor) {
	for name := range strings.SplitSeq(p.path, ".") {
		f := d.Fields().ByName(protoreflect.Name(name))
		if f == nil {
			panic("no field " + p.path + " in " + string(d.Name())) // At the start of the server.
		}
		path, d = append(path, f), f.Message()
	}
	return path
}

// in returns the value of the part in a message, and whether it has one.
func (p part) in(m protoreflect.Message) (protoreflect.FieldDescriptor, protoreflect.Value, bool) {
	path := p.fields(m.Descriptor())
	for _, f := range path[:len(path)-1] {
		m = m.Get(f).Message() // One that is not set is empty.
	}
	last := path[len(path)-1]
	return last, m.Get(last), m.Has(last)
}

// parts returns pieces of a message: what is there once, and the entries of the lists.
func parts(m protoreflect.Message, wanted []part) (once map[string]any, entries []entry) {
	once = map[string]any{}
	for place, p := range wanted {
		f, v, ok := p.in(m)
		if !ok {
			continue
		}
		if !f.IsList() {
			if value, ok := plainValue(f, v); ok {
				once[p.title()] = value
			}
			continue
		}
		key, only := strings.Fields(p.key), strings.Fields(p.only)
		for i := range v.List().Len() {
			one := v.List().Get(i)
			e := entry{list: p.title(), place: place, value: func() any {
				if f.Message() != nil {
					return plain(one.Message(), only...)
				}
				value, _ := plainValue(f, one)
				return value
			}}
			switch {
			case p.key == inOrder:
				e.key = fmt.Sprintf("%020d", i)
			case p.path == "hexes": // By its last hex, so that a run that was cut anew since the last page is not left out.
				run := one.Message().Interface().(*pb.HexRun)
				e.key = fmt.Sprintf("%05d%s%05d", run.GetRow(), separator, int(run.GetColumn())+len(run.GetTerrain()))
			case f.Message() == nil:
				e.key = one.String()
			default:
				e.key = keyOf(one.Message(), key)
			}
			entries = append(entries, e)
		}
	}
	return once, entries
}

// result returns the schema of an answer with some parts of a message.
func result(d protoreflect.MessageDescriptor, wanted []part, more map[string]any) map[string]any {
	messages, properties := schema{}, more
	for _, p := range wanted {
		path := p.fields(d)
		properties[p.title()] = messages.field(path[len(path)-1], strings.Fields(p.only)...)
	}
	return map[string]any{"type": "object", "properties": properties, "$defs": map[string]any(messages), "additionalProperties": false}
}

func whole(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func text(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// arguments returns the schema of the arguments of a tool.
func arguments(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": append([]string{}, required...), "additionalProperties": false}
}

// The descriptions are the same for everybody. Nothing that a player wrote may get into one.
const units = "Amounts of goods and money are in thousandths. A tick is 200 ms, an economy tick a minute (300 ticks) and an hour 18000 ticks. " +
	"What is 0, false or empty is left out."

const pages = "If there is a next_cursor, more follows. Each page is from the tick that it names."

// The parts of the view that each tool returns.
var (
	// overviews are the parts of get_nation_overview, by the argument part.
	overviews = map[string][]part{
		"economy": {
			{path: "economy.finances"},
			{path: "economy.governance"},
			{path: "economy.transport"},
			{path: "economy.stock", key: "good"},
			{path: "economy.flows", key: "good reason"},
			{path: "economy.provinces", key: "province", only: "province unrest unrest_per_hour hunger"},
			{path: "sieges", key: "province besieger"},
			{path: "occupations", key: "province"},
			{path: "blockades.blockades", key: "province blockader"},
		},
		"technology":  {{path: "technology.needed"}, {path: "technology.queue", key: inOrder}, {path: "technology.known"}, {path: "technology.unknown", key: "technology"}},
		"recruitment": {{path: "economy.unit_terms", key: "unit"}},
		"espionage": {
			{path: "espionage.recruit_price"},
			{path: "espionage.most_spies"},
			{path: "espionage.spies", key: "id"},
			{path: "espionage.missions", key: "mission"},
			{path: "espionage.reports", key: "number"},
		},
		"standing_orders": {{path: "standing_orders.reserves", key: "good"}, {path: "standing_orders.rules", key: inOrder}},
		"history":         {{path: "historical_events.questions", key: "event"}, {path: "historical_events.happened", key: "event"}},
	}
	region = []part{
		{path: "hexes"}, {path: "towns", key: "row column"}, {path: "units", key: "id"}, {path: "last_seen_units", key: "row column owner type"},
	}
	ownUnits     = []part{{path: "units", key: "id"}}
	ownProvinces = []part{{path: "economy.provinces", key: "province"}}
	market       = []part{
		{path: "market.offers", key: "id"},
		{path: "market.own_offers", key: "id"},
		{path: "market.cargo", key: "good partner arrival_tick"},
		{path: "market.partners", key: "nation"},
		{path: "market.raids", key: "number"},
		{path: "market.prices", key: "good hour_tick"},
	}
	diplomacy = []part{
		{path: "congress"},
		{path: "scoreboard"},
		{path: "relations", key: "nation"},
		{path: "treaties.treaties", key: "nation number"},
		{path: "contracts", key: "nation number term"},
		{path: "warfare.wars", key: "aggressor defender"},
		{path: "warfare.truces", key: "nation"},
		{path: "warfare.causes", name: "causes_for_war"},
		{path: "obligations.pacts", key: "nation"},
		{path: "obligations.notices", key: "nation given", name: "war_notices"},
		{path: "obligations.calls", key: "nation enemy received", name: "calls_to_war"},
		{path: "peace_talks.points", key: "nation", name: "war_points"},
		{path: "peace_talks.conferences", key: "nation", name: "peace_conferences"},
		{path: "embassies", key: "nation"},
		{path: "minor_nations", key: "nation"},
		{path: "vassalages.vassals", key: "nation"},
		{path: "vassalages.annexed", key: "nation", name: "annexed_nations"},
		{path: "eliminated", key: "nation"},
	}
	// events is of a report and not of a view.
	happened = []part{{path: "from_tick"}, {path: "to_tick"}, {path: "others"}, {path: "lines", name: "events"}, {path: "rest"}}
)

// addViewTool adds a tool that returns parts of the view of a seat, in pages. In has the arguments besides the match and the
// page. cut says which parts they are for these arguments, and may return a copy of the view with less in it.
func addViewTool[In interface {
	match() string
	page() paging
	arguments() any
}](s *Server, tool *mcp.Tool, all []part, own map[string]any, cut func(*pb.ViewSnapshot, In) (*pb.ViewSnapshot, []part, error)) {
	own[matchArgument] = text("the ID of the match")
	tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
	tool.InputSchema = arguments(pagingArguments(own), matchArgument)
	tool.OutputSchema = result((&pb.ViewSnapshot{}).ProtoReflect().Descriptor(), all, map[string]any{
		"tick": whole("the tick that this is from"), "nation": text("the key of your nation"), "next_cursor": text("for the next page, if there is one"),
	})
	tool.Description += " " + units + " " + pages
	addMatchTool(s, ScopeRead, tool, func(ctx context.Context, at seat, in In) (map[string]any, error) {
		view, err := s.cfg.Views.View(ctx, Seat{at.match, at.user, at.no})
		if err != nil {
			return nil, viewProblem(err)
		}
		less, wanted, err := cut(view, in)
		if err != nil {
			return nil, err
		}
		out, entries := parts(less.ProtoReflect(), wanted)
		if in.page().Cursor != "" { // The first page has what is there only once.
			out = map[string]any{}
		}
		out["tick"], out["nation"] = view.GetTick(), view.GetNation()
		b := book{tool.Name, string(at.match), string(at.user), at.no, in.arguments()}
		return out, s.page(ctx, b, in.page(), entries, out)
	})
}

// addReadTools adds the tools that show something, and change nothing.
func addReadTools(s *Server) {
	addTool(s, ScopeRead, &mcp.Tool{
		Name: "list_matches",
		Description: "Lists the matches in which the player lets this agent play now. Only one with the status running can be read. " +
			"With names it also has what their hosts have called them. " + untrustedHelp + " " + pagesOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: arguments(pagingArguments(map[string]any{
			"names": map[string]any{"type": "boolean", "description": "also return the names of the matches, which people wrote; false if not given"},
		})), OutputSchema: matchesSchema(),
	}, s.listMatches)
	addTool(s, ScopeRead, &mcp.Tool{
		Name: "get_rules",
		Description: "Returns the public rules of the game about one topic: names, costs, recipes and limits. They are the same in every match. " +
			"Money has an empty good. Amounts are in thousandths. " + pagesOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: arguments(pagingArguments(map[string]any{
			"topic": map[string]any{"type": "string", "enum": topics(), "description": "numbers has the limits and prices that belong to no other topic"},
		}), "topic"),
		OutputSchema: rulesSchema(),
	}, s.getRules)

	addViewTool(s, &mcp.Tool{
		Name: "get_nation_overview",
		Description: "Shows how the player's nation is doing. The part economy has money, stock, overextension, the unrest and hunger of each province, and " +
			"sieges, occupations and blockades. The other parts have its technology, what recruits cost, its spies, its standing orders and historical events.",
	}, allOverviews(), map[string]any{
		"part": map[string]any{"type": "string", "enum": overviewNames(), "description": "what to show, economy if not given"},
	}, func(view *pb.ViewSnapshot, in overviewCall) (*pb.ViewSnapshot, []part, error) {
		wanted, ok := overviews[in.Part]
		if in.Part != "" && !ok {
			return nil, nil, problem("There is no such part.")
		}
		if in.Part == "" {
			wanted = overviews["economy"]
		}
		return view, wanted, nil
	})
	addViewTool(s, &mcp.Tool{
		Name: "get_map_region",
		Description: fmt.Sprintf("Shows what the player knows of a part of the map, up to %d hexes wide and %d high: terrain, owners, towns and all units there. "+
			"Name either the west and north edge or a province to put in the middle. The map has columns 0 to %d, which go round the world, and rows 0 to %d. "+
			"Hexes that are not in the answer are unexplored.", mostWidth, mostHeight, mapWidth-1, mapHeight-1),
	}, region, map[string]any{
		"column":   map[string]any{"type": "integer", "minimum": 0, "maximum": mapWidth - 1, "description": "the west edge"},
		"row":      map[string]any{"type": "integer", "minimum": 0, "maximum": mapHeight - 1, "description": "the north edge"},
		"province": text("the key of a province, instead of column and row"),
		"width":    map[string]any{"type": "integer", "minimum": 1, "maximum": mostWidth, "description": fmt.Sprintf("%d if not given", usualWidth)},
		"height":   map[string]any{"type": "integer", "minimum": 1, "maximum": mostHeight, "description": fmt.Sprintf("%d if not given", usualHeight)},
	}, func(view *pb.ViewSnapshot, in regionCall) (*pb.ViewSnapshot, []part, error) {
		at, err := in.area(view)
		return at.cut(view), region, err
	})
	addViewTool(s, &mcp.Tool{
		Name:        "list_units",
		Description: "Lists the units of the player's nation. Those of others are in get_map_region.",
	}, ownUnits, map[string]any{}, func(view *pb.ViewSnapshot, _ listCall) (*pb.ViewSnapshot, []part, error) {
		return &pb.ViewSnapshot{Units: keep(view.GetUnits(), func(u *pb.Unit) bool { return u.GetOwner() == view.GetNation() })}, ownUnits, nil
	})
	addViewTool(s, &mcp.Tool{
		Name:        "list_provinces",
		Description: "Lists the provinces of the player's nation with their people, buildings, queues, deposits, unrest and load.",
	}, ownProvinces, map[string]any{}, func(view *pb.ViewSnapshot, _ listCall) (*pb.ViewSnapshot, []part, error) {
		return view, ownProvinces, nil
	})
	addViewTool(s, &mcp.Tool{
		Name:        "get_market",
		Description: "Shows the world market as the player's nation knows it: open offers, its own offers and cargo, tariffs, raids and recent prices.",
	}, market, map[string]any{"good": text("the key of a good, to leave out offers, cargo, raids and prices of others")},
		func(view *pb.ViewSnapshot, in marketCall) (*pb.ViewSnapshot, []part, error) {
			m := view.GetMarket()
			if in.Good == "" || m == nil {
				return view, market, nil
			}
			return &pb.ViewSnapshot{Market: &pb.Market{
				Offers:    keep(m.GetOffers(), func(o *pb.Offer) bool { return o.GetGood() == in.Good }),
				OwnOffers: keep(m.GetOwnOffers(), func(o *pb.OwnOffer) bool { return o.GetGood() == in.Good }),
				Cargo:     keep(m.GetCargo(), func(c *pb.Cargo) bool { return c.GetGood() == in.Good }),
				Partners:  m.GetPartners(),
				Prices:    keep(m.GetPrices(), func(p *pb.MarketPrice) bool { return p.GetGood() == in.Good }),
				Raids:     keep(m.GetRaids(), func(r *pb.Raid) bool { return r.GetGood() == in.Good }),
			}}, market, nil
		})
	addViewTool(s, &mcp.Tool{
		Name: "get_diplomacy",
		Description: "Shows how the player's nation stands with others: relations, treaties, proposals, loans, wars, pacts, calls to war, peace talks, embassies, " +
			"minor nations, vassals, the Congress and the scoreboard.",
	}, diplomacy, map[string]any{}, func(view *pb.ViewSnapshot, _ listCall) (*pb.ViewSnapshot, []part, error) {
		return view, diplomacy, nil
	})
	report := (&pb.AwayReport{}).ProtoReflect().Descriptor()
	addMatchTool(s, ScopeRead, &mcp.Tool{
		Name: "get_events_since",
		Description: "Summarizes what happened to the player's nation after a tick, as the game tells a player who was away: wars, sieges, proposals that wait and so on. " +
			"It goes back 7 days of play, and never to the time before the player had the nation. To follow a match, call it with the to_tick of the last answer. " + units,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: arguments(map[string]any{
			matchArgument: text("the ID of the match"),
			"tick":        map[string]any{"type": "integer", "minimum": 0, "maximum": 1<<32 - 1, "description": "0 if not given, for all that is kept"},
		}, matchArgument),
		OutputSchema: result(report, happened, map[string]any{}),
	}, func(ctx context.Context, at seat, in eventsCall) (map[string]any, error) {
		report, err := s.cfg.Views.Report(ctx, Seat{at.match, at.user, at.no}, in.Tick)
		if err != nil {
			return nil, viewProblem(err)
		}
		out, entries := parts(report.ProtoReflect(), happened)
		// At most 20 entries, so there is never a second page. The order of the lists says what matters more.
		for _, e := range entries {
			list, _ := out[e.list].([]any)
			out[e.list] = append(list, e.value())
		}
		return out, nil
	})
}

const pagesOnly = "If there is a next_cursor, more follows."

// The arguments of the tools.
type (
	listCall struct {
		inMatch
		paging
	}
	overviewCall struct {
		inMatch
		paging
		Part string `json:"part"`
	}
	regionCall struct {
		inMatch
		paging
		Column   *int   `json:"column"`
		Row      *int   `json:"row"`
		Province string `json:"province"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
	}
	marketCall struct {
		inMatch
		paging
		Good string `json:"good"`
	}
	matchesCall struct {
		paging
		Names bool `json:"names"`
	}
	eventsCall struct {
		inMatch
		Tick uint32 `json:"tick"`
	}
	rulesCall struct {
		paging
		Topic string `json:"topic"`
	}
)

func (p paging) page() paging         { return p }
func (listCall) arguments() any       { return nil }
func (c overviewCall) arguments() any { return c.Part }
func (c marketCall) arguments() any   { return c.Good }
func (c regionCall) arguments() any {
	return []any{c.Column, c.Row, c.Province, c.Width, c.Height}
}

func overviewNames() []string {
	return []string{"economy", "technology", "recruitment", "espionage", "standing_orders", "history"}
}

func allOverviews() (all []part) {
	for _, name := range overviewNames() {
		all = append(all, overviews[name]...)
	}
	return all
}

// keep returns the entries that are wanted, and leaves the list as it is.
func keep[T any](list []T, wanted func(T) bool) (kept []T) {
	for _, one := range list {
		if wanted(one) {
			kept = append(kept, one)
		}
	}
	return kept
}

// area is a rectangle of the map that may go round the world.
type area struct{ column, row, width, height int }

func (a area) has(column, row uint32) bool {
	return int(row) >= a.row && int(row) < a.row+a.height && (int(column)-a.column+mapWidth)%mapWidth < a.width
}

// area returns the region that a call means. A province in the middle is found only by what the player knows of the map, so one
// that is hidden and one that does not exist get the same answer.
func (c regionCall) area(view *pb.ViewSnapshot) (area, error) {
	a := area{width: c.Width, height: c.Height}
	if a.width == 0 {
		a.width = usualWidth
	}
	if a.height == 0 {
		a.height = usualHeight
	}
	switch {
	case c.Province == "" && c.Column != nil && c.Row != nil:
		a.column, a.row = *c.Column, *c.Row
		return a, nil
	case c.Province == "" || c.Column != nil || c.Row != nil:
		return a, problem("Name either column and row or a province.")
	}
	column, row, ok := middle(view, c.Province)
	if !ok {
		return a, problem("The player knows no such province.")
	}
	a.column, a.row = (column-a.width/2+mapWidth)%mapWidth, max(0, min(row-a.height/2, mapHeight-a.height))
	return a, nil
}

// middle returns the hex of the town of a province, or of its first known hex if no town is known.
func middle(view *pb.ViewSnapshot, province string) (column, row int, ok bool) {
	for _, run := range view.GetHexes() {
		if run.GetProvince() != province {
			continue
		}
		from, to := run.GetColumn(), int(run.GetColumn())+len(run.GetTerrain())
		if !ok {
			column, row, ok = int(from), int(run.GetRow()), true
		}
		for _, town := range view.GetTowns() {
			if town.GetRow() == run.GetRow() && town.GetColumn() >= from && int(town.GetColumn()) < to {
				return int(town.GetColumn()), int(town.GetRow()), true
			}
		}
	}
	return column, row, ok
}

// cut returns what a view has in an area.
func (a area) cut(view *pb.ViewSnapshot) *pb.ViewSnapshot {
	less := &pb.ViewSnapshot{
		Towns:         keep(view.GetTowns(), func(t *pb.Town) bool { return a.has(t.GetColumn(), t.GetRow()) }),
		Units:         keep(view.GetUnits(), func(u *pb.Unit) bool { return a.has(u.GetColumn(), u.GetRow()) }),
		LastSeenUnits: keep(view.GetLastSeenUnits(), func(u *pb.Unit) bool { return a.has(u.GetColumn(), u.GetRow()) }),
	}
	for _, run := range view.GetHexes() {
		if int(run.GetRow()) < a.row || int(run.GetRow()) >= a.row+a.height {
			continue
		}
		// An area that goes round the world is two pieces of a row.
		for _, start := range []int{a.column - mapWidth, a.column} {
			from := max(int(run.GetColumn()), start)
			to := min(int(run.GetColumn())+len(run.GetTerrain()), start+a.width)
			if from >= to {
				continue
			}
			less.Hexes = append(less.Hexes, &pb.HexRun{
				Column: uint32(from), Row: run.GetRow(), //nolint:gosec // On the map.
				Terrain:  run.GetTerrain()[from-int(run.GetColumn()) : to-int(run.GetColumn())],
				Province: run.GetProvince(), Visible: run.GetVisible(), LastSeenTick: run.GetLastSeenTick(), Owner: run.GetOwner(), Occupier: run.GetOccupier(),
			})
		}
	}
	return less
}

// place is a match in which the agent may play.
type place struct {
	MatchID string `json:"match_id"`
	// Name was written by a player, so it may say anything. It is there only for an agent that asks for it.
	Name      *untrusted `json:"untrusted_match_name,omitempty"`
	Status    string     `json:"status"`
	Suspended bool       `json:"suspended"`
	Tutorial  bool       `json:"tutorial"`
	SeatNo    int        `json:"seat_no"`
	Nation    string     `json:"nation"`
	Scopes    []string   `json:"scopes"`
	EndsAt    *time.Time `json:"ends_at"`
}

func matchesSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "$defs": untrustedSchema(), "properties": map[string]any{
		"matches": map[string]any{"type": "array", "items": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"match_id":             text("the ID for the other tools"),
			"untrusted_match_name": marked("what the host has called the match, if the argument names is true"),
			"status":               map[string]any{"type": "string", "enum": []string{store.StatusLobby, store.StatusStarting, store.StatusRunning, store.StatusPaused}},
			"suspended":            map[string]any{"type": "boolean", "description": "the match stands still because the game was updated, until the operator does something, whatever its status"},
			"tutorial":             map[string]any{"type": "boolean"},
			"seat_no":              whole("the number of the player's seat"),
			"nation":               text("the key of the player's nation, empty as long as there is none"),
			"scopes":               map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "what this agent may do in this match"},
			"ends_at":              map[string]any{"type": []string{"string", "null"}, "description": "when that ends, null if it lasts as long as the match"},
		}}},
		"next_cursor": text("for the next page, if there is one"),
	}, "required": []string{"matches"}}
}

// listMatches has only matches with a grant for this agent, and of them only what the player reads in the lobby. Names of other
// players are left out.
func (s *Server) listMatches(ctx context.Context, from *caller, in matchesCall) (map[string]any, error) {
	places, err := s.cfg.Grants.AgentPlaces(ctx, from.user.ID, from.client)
	if err != nil {
		return nil, err
	}
	entries := make([]entry, 0, len(places))
	for _, p := range places {
		entries = append(entries, entry{list: "matches", key: string(p.Match), value: func() any {
			var name *untrusted
			if in.Names {
				name = mark(p.Name, byHost, mostMatchName)
			}
			return place{string(p.Match), name, p.Status, p.Suspended, p.Tutorial, p.No, p.Nation, common(from.scopes, p.Scopes), p.EndsAt}
		}})
	}
	out := map[string]any{"matches": []any{}}
	return out, s.page(ctx, book{tool: "list_matches", user: string(from.user.ID), arguments: in.Names}, in.paging, entries, out)
}

// rules is the public data of the game, by topic.
type rules struct {
	// lists have entries with a key.
	lists map[string][]entry
	// numbers is all the rest.
	numbers map[string]json.RawMessage
}

// ruleLists says where the catalogue has the lists of each topic.
var ruleLists = map[string]string{
	"goods": "goods", "buildings": "buildings", "units": "units", "technologies": "techs", "nations": "nations", "provinces": "provinces",
	"historical_events": "events",
}

const numbersTopic = "numbers"

func topics() []string {
	return []string{"goods", "buildings", "units", "technologies", "nations", "provinces", "historical_events", numbersTopic}
}

// readRules reads the catalogue that browsers get too.
func readRules(catalogue []byte) (*rules, error) {
	r := &rules{lists: map[string][]entry{}}
	if err := json.Unmarshal(catalogue, &r.numbers); err != nil {
		return nil, fmt.Errorf("read the catalogue: %w", err)
	}
	for topic, name := range ruleLists {
		var list []json.RawMessage
		if err := json.Unmarshal(r.numbers[name], &list); err != nil {
			return nil, fmt.Errorf("read %s of the catalogue: %w", name, err)
		}
		delete(r.numbers, name)
		for _, one := range list {
			var named struct{ Key string }
			if err := json.Unmarshal(one, &named); err != nil || named.Key == "" {
				return nil, fmt.Errorf("an entry of %s in the catalogue has no key: %w", name, err)
			}
			r.lists[topic] = append(r.lists[topic], entry{list: "entries", key: named.Key, value: func() any { return one }})
		}
	}
	return r, nil
}

func rulesSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"topic": text("what was asked for"),
		"entries": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "properties": map[string]any{"key": text("the name in all other tools")}, "required": []string{"key"},
		}},
		numbersTopic:  map[string]any{"type": "object", "description": "limits, costs and points, by what they are about"},
		"next_cursor": text("for the next page, if there is one"),
	}, "required": []string{"topic"}}
}

func (s *Server) getRules(ctx context.Context, from *caller, in rulesCall) (map[string]any, error) {
	out := map[string]any{"topic": in.Topic}
	if in.Topic == numbersTopic {
		out[numbersTopic] = s.rules.numbers
		return out, nil
	}
	if !slices.Contains(topics(), in.Topic) {
		return nil, problem("There is no such topic.")
	}
	b := book{tool: "get_rules", user: string(from.user.ID), arguments: in.Topic}
	return out, s.page(ctx, b, in.paging, slices.Clone(s.rules.lists[in.Topic]), out)
}
