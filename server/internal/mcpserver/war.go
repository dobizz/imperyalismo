package mcpserver

import (
	"encoding/json"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// The arguments of the military tools.
type (
	unitsCall struct {
		ordering
		Action      string    `json:"action"`
		Units       []string  `json:"units"`
		Column      *uint32   `json:"column"`
		Row         *uint32   `json:"row"`
		AttackOnWay *bool     `json:"attack_on_way"`
		Formation   string    `json:"formation"`
		Target      string    `json:"target"`
		Waypoints   []hexCall `json:"waypoints"`
		Ward        string    `json:"ward"`
		Stance      string    `json:"stance"`
		Ship        string    `json:"ship"`
	}
	hexCall struct {
		Column uint32 `json:"column"`
		Row    uint32 `json:"row"`
	}
	recruitCall struct {
		ordering
		Action      string  `json:"action"`
		Province    string  `json:"province"`
		Unit        string  `json:"unit"`
		Recruitment *uint32 `json:"recruitment"`
		Position    *uint32 `json:"position"`
	}
	disbandCall struct {
		ordering
		Unit string `json:"unit"`
	}
	standingCall struct {
		ordering
		Action   string          `json:"action"`
		Rule     *uint32         `json:"rule"`
		On       *bool           `json:"on"`
		Kind     json.RawMessage `json:"kind"`
		Position *uint32         `json:"position"`
	}
)

const (
	noUnit = problem("The IDs of units and ships must be those of list_units, and that of a target one of get_map_region. The order was not given.")
	noHex  = problem("The order needs both column and row. It was not given.")
)

// destructive is for a tool that can end something for good. A client then asks the person first, if it asks at all.
func destructive() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true}
}

func addMilitaryTools(s *Server) {
	list := func(description string, items map[string]any) map[string]any {
		return map[string]any{"type": "array", "items": items, "description": description}
	}
	addOrderTool(s, ScopeMilitary, &mcp.Tool{
		Name: "order_units",
		Description: "Orders units of the player's nation. A new order takes the place of the old one, and either all units of a call take it or none. " +
			"move goes to a hex, stop ends the orders, attack goes after a unit of another nation as long as it is seen, patrol goes along waypoints and back, " +
			"guard stays near an own unit or a hex, set_stance says what units do by themselves, embark boards a ship, and disembark lands who is aboard ships. " +
			"list_units shows the units, and get_map_region those of others.",
	}, map[string]any{
		"action":        choice("what to do", "move", "stop", "attack", "patrol", "guard", "set_stance", "embark", "disembark"),
		"units":         list("the IDs of the units, at most 400; for disembark those of the ships", map[string]any{"type": "string"}),
		"column":        number("the hex, for move, disembark, and guard without a ward"),
		"row":           number("the same"),
		"attack_on_way": map[string]any{"type": "boolean", "description": "for move: go after hostile units that come near"},
		"formation":     choice("for move: each at its own speed, or all at that of the slowest", "loose", "together"),
		"target":        text("for attack: the ID of the unit"),
		"waypoints": list("for patrol: 1 to 8 hexes", map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"column", "row"},
			"properties": map[string]any{"column": number("the hex"), "row": number("the same")},
		}),
		"ward":   text("for guard: the ID of an own unit that is not among the units"),
		"stance": choice("for set_stance: stay, engage only what is next to them, or go after what comes near", enumNames(pb.Stance(0).Descriptor())...),
		"ship":   text("for embark: the ID of the ship"),
	}, []string{"action", "units"}, unitsCall.command)
	addOrderTool(s, ScopeMilitary, &mcp.Tool{
		Name: "recruit_units",
		Description: "Changes the recruitment queue of a province of the player's nation. recruit adds one unit to its end, move changes the place of an entry and cancel takes one out. " +
			"The training starts once the nation has the cost and the province the people, so being accepted does not mean being paid. " +
			"The part recruitment of get_nation_overview shows what a unit takes, and list_provinces the queues.",
	}, map[string]any{
		"action":      choice("what to do", "recruit", "move", "cancel"),
		"province":    text("the key of the province"),
		"unit":        text("the key of the unit, for recruit"),
		"recruitment": number("the number of the entry in the queue, for move and cancel"),
		"position":    number("the new place in the queue, where 0 is the first and more than there are is the last, for move"),
	}, []string{"action", "province"}, recruitCall.command)
	addOrderTool(s, ScopeMilitary, &mcp.Tool{
		Name:        "disband_unit",
		Description: "Ends a unit of the player's nation for good. Its people go back to work, and nothing is paid back.",
		Annotations: destructive(),
	}, map[string]any{"unit": text("the ID of the unit in list_units")}, []string{"unit"}, disbandCall.command)
	addOrderTool(s, ScopeEconomy+" "+ScopeMilitary+" "+ScopeDiplomacy, &mcp.Tool{
		Name: "set_standing_orders",
		Description: "Changes the rules that the server follows for the player's nation, also while nobody is there. put adds a rule to the end of the list or replaces one, " +
			"move changes its priority and remove takes it out. The part standing_orders of get_nation_overview shows the list, in the form that kind takes here. " +
			"No rule ever agrees to a vassalage or an annexation.",
	}, map[string]any{
		"action":   choice("what to do", "put", "move", "remove"),
		"rule":     number("the number of the rule; without it, put adds a new one"),
		"on":       map[string]any{"type": "boolean", "description": "for put: whether the rule counts"},
		"kind":     kindOfRule(),
		"position": number("for move: the new place, where 0 is the first and more than there are is the last"),
	}, []string{"action"}, standingCall.command)
}

// ruleKinds are the fields of PutRule that say what a rule wants.
func ruleKinds() map[string]bool {
	kinds := map[string]bool{}
	fields := (&pb.PutRule{}).ProtoReflect().Descriptor().Oneofs().ByName("kind").Fields()
	for i := range fields.Len() {
		kinds[string(fields.Get(i).Name())] = true
	}
	return kinds
}

func kindOfRule() map[string]any {
	schema := form((&pb.PutRule{}).ProtoReflect().Descriptor())
	properties, _ := schema["properties"].(map[string]any)
	for name := range properties {
		if !ruleKinds()[name] {
			delete(properties, name)
		}
	}
	about, _ := schema["description"].(string)
	schema["description"] = "For put: what the rule does. " + about
	return schema
}

// unitID reads the ID of a unit. A missing one is 0, which the match refuses.
func unitID(id string) (uint64, error) {
	if id == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return 0, noUnit
	}
	return n, nil
}

func (c unitsCall) command() (*pb.Command, error) {
	units := make([]uint64, len(c.Units))
	for i, id := range c.Units {
		var err error
		if units[i], err = unitID(id); err != nil {
			return nil, err
		}
	}
	has := given{
		"column": c.Column != nil, "row": c.Row != nil, "attack_on_way": c.AttackOnWay != nil, "formation": c.Formation != "", "target": c.Target != "",
		"waypoints": c.Waypoints != nil, "ward": c.Ward != "", "stance": c.Stance != "", "ship": c.Ship != "",
	}
	needsHex := func() error {
		if c.Column == nil || c.Row == nil {
			return noHex // Or 0 would send the units to a corner of the map.
		}
		return nil
	}
	switch c.Action {
	case "move":
		if err := has.only(c.Action, "column", "row", "attack_on_way", "formation"); err != nil {
			return nil, err
		}
		formation, _ := enumNumber(pb.Formation(0).Descriptor(), c.Formation)
		return &pb.Command{Intention: &pb.Command_MoveUnits{MoveUnits: &pb.MoveUnits{
			Units: units, Column: value(c.Column), Row: value(c.Row), Attack: c.AttackOnWay != nil && *c.AttackOnWay, Formation: pb.Formation(formation),
		}}}, needsHex()
	case "stop":
		return &pb.Command{Intention: &pb.Command_StopUnits{StopUnits: &pb.StopUnits{Units: units}}}, has.only(c.Action)
	case "attack":
		if err := has.only(c.Action, "target"); err != nil {
			return nil, err
		}
		target, err := unitID(c.Target)
		return &pb.Command{Intention: &pb.Command_AttackUnit{AttackUnit: &pb.AttackUnit{Units: units, Target: target}}}, err
	case "patrol":
		order := &pb.PatrolUnits{Units: units}
		for _, h := range c.Waypoints {
			order.Waypoints = append(order.Waypoints, &pb.Waypoint{Column: h.Column, Row: h.Row})
		}
		return &pb.Command{Intention: &pb.Command_PatrolUnits{PatrolUnits: order}}, has.only(c.Action, "waypoints")
	case "guard":
		order := &pb.GuardUnits{Units: units}
		if c.Ward != "" {
			ward, err := unitID(c.Ward)
			if err != nil {
				return nil, err
			}
			order.Ward = &pb.GuardUnits_Unit{Unit: ward}
			return &pb.Command{Intention: &pb.Command_GuardUnits{GuardUnits: order}}, has.only(c.Action, "ward")
		}
		if err := has.only(c.Action, "column", "row"); err != nil {
			return nil, err
		}
		order.Ward = &pb.GuardUnits_Hex{Hex: &pb.Waypoint{Column: value(c.Column), Row: value(c.Row)}}
		return &pb.Command{Intention: &pb.Command_GuardUnits{GuardUnits: order}}, needsHex()
	case "set_stance":
		stance, _ := enumNumber(pb.Stance(0).Descriptor(), c.Stance)
		return &pb.Command{Intention: &pb.Command_SetStance{SetStance: &pb.SetStance{Units: units, Stance: pb.Stance(stance)}}}, has.only(c.Action, "stance")
	case "embark":
		if err := has.only(c.Action, "ship"); err != nil {
			return nil, err
		}
		ship, err := unitID(c.Ship)
		return &pb.Command{Intention: &pb.Command_EmbarkUnits{EmbarkUnits: &pb.EmbarkUnits{Units: units, Ship: ship}}}, err
	case "disembark":
		if err := has.only(c.Action, "column", "row"); err != nil {
			return nil, err
		}
		return &pb.Command{Intention: &pb.Command_DisembarkShips{DisembarkShips: &pb.DisembarkShips{
			Ships: units, Column: value(c.Column), Row: value(c.Row),
		}}}, needsHex()
	}
	return nil, noSuchAction
}

func (c recruitCall) command() (*pb.Command, error) {
	has := given{"unit": c.Unit != "", "recruitment": c.Recruitment != nil, "position": c.Position != nil}
	switch c.Action {
	case "recruit":
		return &pb.Command{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: c.Province, Unit: c.Unit}}}, has.only(c.Action, "unit")
	case "move":
		return &pb.Command{Intention: &pb.Command_MoveRecruitment{MoveRecruitment: &pb.MoveRecruitment{
			Province: c.Province, Recruitment: value(c.Recruitment), Position: value(c.Position),
		}}}, has.only(c.Action, "recruitment", "position")
	case "cancel":
		return &pb.Command{Intention: &pb.Command_CancelRecruitment{CancelRecruitment: &pb.CancelRecruitment{
			Province: c.Province, Recruitment: value(c.Recruitment),
		}}}, has.only(c.Action, "recruitment")
	}
	return nil, noSuchAction
}

func (c disbandCall) command() (*pb.Command, error) {
	id, err := unitID(c.Unit)
	return &pb.Command{Intention: &pb.Command_DisbandUnit{DisbandUnit: &pb.DisbandUnit{Unit: id}}}, err
}

func (c standingCall) command() (*pb.Command, error) {
	has := given{"on": c.On != nil, "kind": c.Kind != nil, "position": c.Position != nil}
	switch c.Action {
	case "put":
		if err := has.only(c.Action, "on", "kind"); err != nil {
			return nil, err
		}
		if c.On == nil {
			return nil, problem("The action put needs on, or nobody could tell whether the rule should count. The order was not given.")
		}
		put := &pb.PutRule{}
		if c.Kind != nil {
			if err := parse(put.ProtoReflect(), c.Kind, "kind"); err != nil {
				return nil, err
			}
		}
		put.Rule, put.On = value(c.Rule), *c.On
		return &pb.Command{Intention: &pb.Command_PutRule{PutRule: put}}, nil
	case "move":
		return &pb.Command{Intention: &pb.Command_MoveRule{MoveRule: &pb.MoveRule{Rule: value(c.Rule), Position: value(c.Position)}}}, has.only(c.Action, "position")
	case "remove":
		return &pb.Command{Intention: &pb.Command_RemoveRule{RemoveRule: &pb.RemoveRule{Rule: value(c.Rule)}}}, has.only(c.Action)
	}
	return nil, noSuchAction
}
