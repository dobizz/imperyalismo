package mcpserver

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// The tools that act turn their arguments into the command that the browser of the player would send, and hand it to Orders. So
// what is allowed, what it costs and what is refused is decided where it is for a browser. Nothing here looks at the rules or at
// the state of the match: an argument that makes no sense goes on as it is, and the match says so. Only what no message could
// say, such as an ID that is no number, is refused here. See "Tools that act" in docs/design/mcp-server.md.

var (
	// ErrCommandID reports a client_command_id that is no UUID in its usual form.
	ErrCommandID = errors.New("invalid command ID")
	// ErrIDUsed reports a client_command_id that the seat has used for something else.
	ErrIDUsed = errors.New("the command ID belongs to another command")
	// ErrForgotten reports a command that was given so long ago that nobody knows its result any more.
	ErrForgotten = errors.New("the result of the command is forgotten")
	// ErrTooManyRequests reports that the player has too much to confirm already.
	ErrTooManyRequests = errors.New("too many requests to the player")
)

// Held is the error for an order that waits for the player, or that the player has not confirmed.
type Held struct {
	// State is "waiting", "declined" or "expired".
	State string
	// Until is when an order that waits runs out. It is zero for one that was only tried.
	Until time.Time
}

func (h *Held) Error() string { return "the order is held for the player: " + h.State }

// The results of an order that the player has to confirm, by the state, and what they mean. See "Ceding land" in
// docs/design/mcp-server.md.
var heldResults = map[string]struct{ result, advice string }{
	"waiting": {"awaits_player", "This gives away the land of the player's nation or makes it a vassal, so nothing happens until the player confirms it in the game, on the page AI agents. You cannot do that. " +
		"Tell the player, and repeat the call with the same client_command_id later to learn the answer."},
	"declined": {"declined_by_player", "The player has said no. Nothing has happened. Do not ask again unless something has changed."},
	"expired":  {"expired", "The player has not answered in time, or has ended your grant. Nothing has happened."},
}

func heldNames() (names []string) {
	for _, state := range []string{"waiting", "declined", "expired"} {
		names = append(names, heldResults[state].result)
	}
	return names
}

// Acting is the seat for which an agent gives an order, and why it may.
type Acting struct {
	Seat
	Right store.AgentRight
}

// Orders takes the commands of agents to the matches, on the way that the commands of browsers take. Its errors are ErrNotRunning,
// ErrNoSeat, also if the grant does not count any more when the match takes the command, those above, and a *Held for an order that
// needs the player.
type Orders interface {
	// Order gives a command and returns its result, no sooner than a browser would get it. The same command with the same ID
	// acts only once.
	Order(ctx context.Context, at Acting, command *pb.Command) (*pb.CommandResult, error)
	// Try says what Order would return if the command ran now, from nothing but what the player may know. Nothing happens.
	Try(ctx context.Context, at Acting, command *pb.Command) (*pb.CommandResult, error)
	// Say writes a message to other players. The same message with the same ID is sent only once.
	Say(ctx context.Context, at Acting, id string, say *pb.SendChat) (pb.ChatResultCode, error)
}

const (
	wrongCommandID   = problem("client_command_id must be a new UUID in small letters, such as 1f0c4a52-9d3e-4b7a-8c61-2e5f7a90b3d4. Choose one for each order.")
	usedCommandID    = problem("This client_command_id was used for something else, which stays as it is. This order was not given. Choose a new UUID for it.")
	forgotten        = problem("This order was given long ago, and its result is not known any more. It was not given again.")
	tooMuchToConfirm = problem("The player has too many of your orders to confirm, or had today. This one was not given, and the player was not asked. Wait for the answers.")
	notTried         = problem("This cannot be tried, because the answer would tell more than the player knows. Nothing has happened. Call it without dry_run to do it.")
	// lostOrder is for a match that stops before the result is known, too.
	lostOrder = problem("The match is not running now. If you gave an order, it may still count. Repeat it with the same client_command_id later to find out: it never acts twice.")
)

func orderProblem(err error) error {
	switch {
	case errors.Is(err, ErrNotRunning):
		return lostOrder
	case errors.Is(err, ErrNoSeat):
		return noGrant
	case errors.Is(err, ErrCommandID):
		return wrongCommandID
	case errors.Is(err, ErrIDUsed):
		return usedCommandID
	case errors.Is(err, ErrForgotten):
		return forgotten
	case errors.Is(err, ErrTooManyRequests):
		return tooMuchToConfirm
	}
	return err
}

// ordering is part of the arguments of every tool that acts.
type ordering struct {
	inMatch
	ClientCommandID string `json:"client_command_id"`
	DryRun          bool   `json:"dry_run"`
}

func (o ordering) order() ordering { return o }

// advice says what each refusal means, in words that are the same whatever stands in the way.
var advice = map[pb.CommandResultCode]string{
	pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED:      "The order makes no sense in any match: something is missing, out of range or not in the rules. Compare it with get_rules.",
	pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED:   "Too many orders at once, and the player at the browser counts too. This one was not given. Try again in a few seconds, with the same client_command_id.",
	pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET: "There is no such target, or it is not the player's, not known to the player, or has no place for this. Which one it is cannot be told.",
	pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE:       "The player's nation cannot do this now: it lacks the goods, the money or a technology, or has reached a limit. The tools that read show which.",
}

const ordersHelp = "Every order needs a client_command_id, a UUID that you choose. If you do not get an answer, repeat the call with the same one: it never acts twice. " +
	"With dry_run nothing happens, and you learn whether the order would be accepted right now."

// addOrderTool adds a tool that acts. command returns the command for the arguments, without its ID. own describes the arguments
// besides those that all have. scope can have several scopes with a space between them, like in a token, and then all are needed.
func addOrderTool[In interface {
	match() string
	order() ordering
}](s *Server, scope string, tool *mcp.Tool, own map[string]any, required []string, command func(In) (*pb.Command, error)) {
	if slices.Contains(strings.Fields(scope), ScopeRead) {
		panic("the tool " + tool.Name + " acts with a scope that is only for reading")
	}
	own[matchArgument] = text("the ID of the match")
	own["client_command_id"] = text("a new UUID in small letters for each order, and the same one to repeat it; not needed with dry_run")
	own["dry_run"] = map[string]any{"type": "boolean", "description": "only say whether the order would be accepted now"}
	if tool.Annotations == nil {
		// Most never destroy anything, and the ID is one of the arguments, so the same call again changes nothing.
		tool.Annotations = &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true}
	}
	tool.InputSchema = arguments(own, append([]string{matchArgument}, required...)...)
	tool.OutputSchema = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"result", "dry_run"}, "properties": map[string]any{
		"client_command_id": text("the order that this is about"),
		"dry_run":           map[string]any{"type": "boolean", "description": "nothing has happened, and the result is what it would be now"},
		"result":            map[string]any{"type": "string", "enum": append(results(), heldNames()...)},
		"expires_at":        text("until when the player can confirm it, for awaits_player"),
		"tick":              whole("when the order ran; not there if that is only a repetition, or if it did not run"),
		"advice":            text("what a refusal means"),
	}}
	tool.Description += " " + ordersHelp
	addMatchTool(s, scope, tool, func(ctx context.Context, at seat, in In) (map[string]any, error) {
		c, err := command(in)
		if err != nil {
			return nil, err
		}
		how := in.order()
		acting := Acting{Seat{at.match, at.user, at.no}, store.AgentRight{Grant: at.grant, Scopes: strings.Fields(scope)}}
		give := s.cfg.Orders.Try
		if how.DryRun && c.GetSetDemands() != nil {
			return nil, notTried
		}
		if !how.DryRun {
			c.ClientCommandId = how.ClientCommandID
			give = s.cfg.Orders.Order
		}
		result, err := give(ctx, acting, c)
		if held, ok := errors.AsType[*Held](err); ok {
			return heldAnswer(held, how)
		}
		if err != nil {
			return nil, orderProblem(err)
		}
		out := map[string]any{"result": resultName(result.GetCode()), "dry_run": how.DryRun}
		if !how.DryRun {
			out["client_command_id"] = result.GetClientCommandId()
		}
		if result.GetTick() > 0 {
			out["tick"] = result.GetTick()
		}
		if why := advice[result.GetCode()]; why != "" {
			out["advice"] = why
		}
		return out, nil
	})
}

// heldAnswer is the answer for an order that the player has to confirm. It says nothing about how the player does that.
func heldAnswer(held *Held, how ordering) (map[string]any, error) {
	known, ok := heldResults[held.State]
	if !ok {
		return nil, held
	}
	out := map[string]any{"result": known.result, "advice": known.advice, "dry_run": how.DryRun}
	if !how.DryRun {
		out["client_command_id"] = how.ClientCommandID
		if held.State == "waiting" {
			out["expires_at"] = held.Until.UTC().Format(time.RFC3339)
		}
	}
	return out, nil
}

func resultName(code pb.CommandResultCode) string {
	return enumName(code.Descriptor().Values().ByNumber(code.Number()))
}

func results() (names []string) {
	for code := pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED; pb.CommandResultCode_name[int32(code)] != ""; code++ {
		names = append(names, resultName(code))
	}
	return names
}

// choice describes an argument that says what a tool does.
func choice(description string, names ...string) map[string]any {
	return map[string]any{"type": "string", "enum": names, "description": description}
}

// number describes an argument for a field of 32 bits. What a sensible number is, the match decides.
func number(description string) map[string]any {
	return map[string]any{"type": "integer", "minimum": 0, "maximum": math.MaxUint32, "description": description}
}

// amount describes an argument for a field of 64 bits.
func amount(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

// given has the names of the arguments that a call has and that only some of the actions of its tool take.
type given map[string]bool

// only returns a problem if a call has an argument that its action does not take. Otherwise the agent would believe that it counts.
func (g given) only(action string, takes ...string) error {
	var needless []string
	for name, is := range g {
		if is && !slices.Contains(takes, name) {
			needless = append(needless, name)
		}
	}
	if len(needless) == 0 {
		return nil
	}
	slices.Sort(needless)
	return problem("The action " + action + " does not take " + strings.Join(needless, " and ") + ". The order was not given.")
}

// noSuchAction can only come from a schema that allows more than the tool knows.
const noSuchAction = problem("There is no such action.")

func value(n *uint32) uint32 {
	if n == nil {
		return 0
	}
	return *n
}

// The arguments of the economy tools.
type (
	constructionCall struct {
		ordering
		Action       string  `json:"action"`
		Province     string  `json:"province"`
		Building     string  `json:"building"`
		Good         string  `json:"good"`
		Construction *uint32 `json:"construction"`
		Position     *uint32 `json:"position"`
	}
	productionCall struct {
		ordering
		Province string `json:"province"`
		Artisans uint32 `json:"artisans"`
		Masters  uint32 `json:"masters"`
	}
	offerCall struct {
		ordering
		Action   string   `json:"action"`
		Side     string   `json:"side"`
		Good     string   `json:"good"`
		Quantity *int64   `json:"quantity"`
		Price    *int64   `json:"price"`
		Partners []string `json:"partners"`
		Offer    string   `json:"offer"`
	}
	researchCall struct {
		ordering
		Action     string  `json:"action"`
		Technology string  `json:"technology"`
		Position   *uint32 `json:"position"`
	}
)

// addEconomyTools adds the tools for the economy of the player's nation.
func addEconomyTools(s *Server) {
	const place = "the new place in the queue, where 0 is the first and more than there are is the last"
	addOrderTool(s, ScopeEconomy, &mcp.Tool{
		Name: "queue_construction",
		Description: "Orders work in a province of the player's nation. build adds a building to the end of its queue, move changes the place of an entry and " +
			"cancel takes one out. survey looks for hidden deposits, and cancel_survey stops that. Work starts once the nation has the cost, " +
			"so being accepted does not mean being paid. list_provinces shows what can be built and what is in the queue.",
	}, map[string]any{
		"action":       choice("what to do", "build", "move", "cancel", "survey", "cancel_survey"),
		"province":     text("the key of the province"),
		"building":     text("the key of the building, for build"),
		"good":         text("what to extract, for build with a building that can extract several goods"),
		"construction": number("the number of the entry in the queue, for move and cancel"),
		"position":     number(place + ", for move"),
	}, []string{"action", "province"}, constructionCall.command)
	addOrderTool(s, ScopeEconomy, &mcp.Tool{
		Name: "set_production",
		Description: "Sets how many workers a province of the player's nation trains, whose labour is what its buildings run on. It replaces the numbers of before, " +
			"so 0 stops the training. Each worker is trained once the nation has the cost.",
	}, map[string]any{
		"province": text("the key of the province"),
		"artisans": number("how many laborers to train as artisans"),
		"masters":  number("how many artisans to train as masters"),
	}, []string{"province", "artisans", "masters"}, productionCall.command)
	addOrderTool(s, ScopeEconomy, &mcp.Tool{
		Name: "post_trade_offer",
		Description: "Posts an offer on the world market, or cancels one of the player's own. The goods or the money are set aside at once. " +
			"Quantities are in thousandths of a unit, and must be whole units. Prices are in thousandths of a ducat per unit.",
	}, map[string]any{
		"action":   choice("what to do", "post", "cancel"),
		"side":     choice("for post", "buy", "sell"),
		"good":     text("the key of the good, for post"),
		"quantity": amount("in thousandths of a unit, for post"),
		"price":    amount("for post: the least that a seller gets once the tariff is taken off, or the most that a buyer pays with it"),
		"partners": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "for post: the keys of the only nations that may take part; all may if it is not given"},
		"offer":    text("for cancel: the ID in own_offers of get_market"),
	}, []string{"action"}, offerCall.command)
	addOrderTool(s, ScopeEconomy, &mcp.Tool{
		Name: "set_research",
		Description: "Changes the research queue of the player's nation. queue adds a technology to its end, move changes its place and cancel takes it out. " +
			"The part technology of get_nation_overview shows the queue.",
	}, map[string]any{
		"action":     choice("what to do", "queue", "move", "cancel"),
		"technology": text("the key of the technology"),
		"position":   number(place + ", for move"),
	}, []string{"action", "technology"}, researchCall.command)
}

func (c constructionCall) command() (*pb.Command, error) {
	has := given{"building": c.Building != "", "good": c.Good != "", "construction": c.Construction != nil, "position": c.Position != nil}
	switch c.Action {
	case "build":
		return &pb.Command{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{
			Province: c.Province, Building: c.Building, Good: c.Good,
		}}}, has.only(c.Action, "building", "good")
	case "move":
		return &pb.Command{Intention: &pb.Command_MoveConstruction{MoveConstruction: &pb.MoveConstruction{
			Province: c.Province, Construction: value(c.Construction), Position: value(c.Position),
		}}}, has.only(c.Action, "construction", "position")
	case "cancel":
		return &pb.Command{Intention: &pb.Command_CancelConstruction{CancelConstruction: &pb.CancelConstruction{
			Province: c.Province, Construction: value(c.Construction),
		}}}, has.only(c.Action, "construction")
	case "survey":
		return &pb.Command{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: c.Province}}}, has.only(c.Action)
	case "cancel_survey":
		return &pb.Command{Intention: &pb.Command_CancelProspecting{CancelProspecting: &pb.CancelProspecting{Province: c.Province}}}, has.only(c.Action)
	}
	return nil, noSuchAction
}

func (c productionCall) command() (*pb.Command, error) {
	return &pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{
		Province: c.Province, Artisans: c.Artisans, Masters: c.Masters,
	}}}, nil
}

func (c offerCall) command() (*pb.Command, error) {
	has := given{
		"side": c.Side != "", "good": c.Good != "", "quantity": c.Quantity != nil, "price": c.Price != nil, "partners": len(c.Partners) > 0, "offer": c.Offer != "",
	}
	switch c.Action {
	case "post":
		offer := &pb.PostOffer{
			Side: map[string]pb.OfferSide{"buy": pb.OfferSide_OFFER_SIDE_BUY, "sell": pb.OfferSide_OFFER_SIDE_SELL}[c.Side], Good: c.Good, Partners: c.Partners,
		}
		if c.Quantity != nil {
			offer.Quantity = *c.Quantity
		}
		if c.Price != nil {
			offer.Price = *c.Price
		}
		return &pb.Command{Intention: &pb.Command_PostOffer{PostOffer: offer}}, has.only(c.Action, "side", "good", "quantity", "price", "partners")
	case "cancel":
		if err := has.only(c.Action, "offer"); err != nil {
			return nil, err
		}
		id, err := strconv.ParseUint(c.Offer, 10, 64)
		if err != nil {
			return nil, problem("offer must be an ID from own_offers of get_market.")
		}
		return &pb.Command{Intention: &pb.Command_CancelOffer{CancelOffer: &pb.CancelOffer{Offer: id}}}, nil
	}
	return nil, noSuchAction
}

func (c researchCall) command() (*pb.Command, error) {
	has := given{"position": c.Position != nil}
	switch c.Action {
	case "queue":
		return &pb.Command{Intention: &pb.Command_QueueResearch{QueueResearch: &pb.QueueResearch{Technology: c.Technology}}}, has.only(c.Action)
	case "move":
		return &pb.Command{Intention: &pb.Command_MoveResearch{MoveResearch: &pb.MoveResearch{
			Technology: c.Technology, Position: value(c.Position),
		}}}, has.only(c.Action, "position")
	case "cancel":
		return &pb.Command{Intention: &pb.Command_CancelResearch{CancelResearch: &pb.CancelResearch{Technology: c.Technology}}}, has.only(c.Action)
	}
	return nil, noSuchAction
}
