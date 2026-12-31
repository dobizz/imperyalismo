package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// The arguments of the tools for diplomacy and chat.
type (
	proposalCall struct {
		ordering
		Action string            `json:"action"`
		Nation string            `json:"nation"`
		Number *uint32           `json:"number"`
		Terms  []json.RawMessage `json:"terms"`
	}
	answerCall struct {
		ordering
		Action string `json:"action"`
		Nation string `json:"nation"`
		Number uint32 `json:"number"`
	}
	warCall struct {
		ordering
		Nation string `json:"nation"`
	}
	callToWarCall struct {
		ordering
		Caller string `json:"caller"`
		Enemy  string `json:"enemy"`
		Join   bool   `json:"join"`
	}
	conferenceCall struct {
		ordering
		Action    string   `json:"action"`
		Nation    string   `json:"nation"`
		Provinces []string `json:"provinces"`
		Money     *int64   `json:"money"`
		Revision  *uint32  `json:"revision"`
	}
	messageCall struct {
		inMatch
		ClientCommandID string `json:"client_command_id"`
		To              string `json:"to"`
		Body            string `json:"body"`
	}
)

const cedingHelp = " What would give away the land of the player's nation, or make it a vassal, does not happen until the player confirms it in the game: " +
	"the result is awaits_player, and the same call again says what became of it."

func addDiplomacyTools(s *Server) {
	const nation, number32 = "the key of the other nation", "the number of the proposal in the treaties of get_diplomacy"
	addOrderTool(s, ScopeDiplomacy, &mcp.Tool{
		Name: "propose_treaty",
		Description: "Proposes a treaty to another nation, or answers its proposal with other terms, which ends that one. In the terms, sender is the player's nation. " +
			"What it would give is set aside at once. The terms have the form in which get_diplomacy shows them." + cedingHelp,
	}, map[string]any{
		"action": choice("what to do", "propose", "counter"),
		"nation": text(nation),
		"number": number("for counter: " + number32),
		"terms":  map[string]any{"type": "array", "items": form((&pb.TreatyTerm{}).ProtoReflect().Descriptor()), "description": "all that is agreed together"},
	}, []string{"action", "nation", "terms"}, proposalCall.command)
	addOrderTool(s, ScopeDiplomacy, &mcp.Tool{
		Name:        "respond_treaty",
		Description: "Signs a proposal of another nation with accept, or ends one with close: it declines a proposal of the other nation, and takes back one of the player." + cedingHelp,
	}, map[string]any{
		"action": choice("what to do", "accept", "close"),
		"nation": text(nation),
		"number": number(number32),
	}, []string{"action", "nation", "number"}, answerCall.command)
	addOrderTool(s, ScopeDiplomacy, &mcp.Tool{
		Name: "declare_war",
		Description: "Declares war on another nation. It cannot be taken back, ends all treaties with that nation as broken, and costs reputation. Ask the player first. " +
			"With a pact the war starts only after a notice. The obligations of get_diplomacy show that, and its warfare the causes for war.",
		Annotations: destructive(),
	}, map[string]any{"nation": text(nation)}, []string{"nation"}, warCall.command)
	addOrderTool(s, ScopeDiplomacy, &mcp.Tool{
		Name: "answer_call",
		Description: "Answers the call of a partner to join its war. Joining starts a war. To refuse a call that binds costs relation and reputation, and ends the pact. " +
			"The calls are in the obligations of get_diplomacy.",
		Annotations: destructive(),
	}, map[string]any{
		"caller": text("the key of the nation that called"),
		"enemy":  text("the key of the nation that it called against"),
		"join":   map[string]any{"type": "boolean", "description": "true to join the war, false to refuse"},
	}, []string{"caller", "enemy", "join"}, callToWarCall.command)
	addOrderTool(s, ScopeDiplomacy, &mcp.Tool{
		Name: "peace_conference",
		Description: "Takes part in a peace conference. open calls one on a nation that is losing a war against the player's, demand replaces what the player's nation asks for there, " +
			"accept agrees to all that is demanded from the player's own nation and makes peace, and refuse ends that conference. " +
			"The peace_talks of get_diplomacy show them. demand has no dry_run: the others at the table see every demand, and its cost would tell more than the player knows." + cedingHelp,
		Annotations: destructive(),
	}, map[string]any{
		"action":    choice("what to do", "open", "demand", "accept", "refuse"),
		"nation":    text("the key of the nation that the conference is on, for open and demand"),
		"provinces": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "for demand: the keys of the provinces, the most important first"},
		"money":     amount("for demand: in thousandths of a ducat"),
		"revision":  number("for accept: the revision of the conference, so that nobody accepts demands that have changed"),
	}, []string{"action"}, conferenceCall.command)
	addChatTool(s)
	addMessagesTool(s)
}

func (c proposalCall) command() (*pb.Command, error) {
	terms := make([]*pb.TreatyTerm, len(c.Terms))
	for i, data := range c.Terms {
		terms[i] = &pb.TreatyTerm{}
		if err := parse(terms[i].ProtoReflect(), data, fmt.Sprintf("terms[%d]", i)); err != nil {
			return nil, err
		}
	}
	has := given{"number": c.Number != nil}
	switch c.Action {
	case "propose":
		return &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: c.Nation, Terms: terms}}}, has.only(c.Action)
	case "counter":
		return &pb.Command{Intention: &pb.Command_CounterTreaty{CounterTreaty: &pb.CounterTreaty{
			Nation: c.Nation, Number: value(c.Number), Terms: terms,
		}}}, nil
	}
	return nil, noSuchAction
}

func (c answerCall) command() (*pb.Command, error) {
	switch c.Action {
	case "accept":
		return &pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: c.Nation, Number: c.Number}}}, nil
	case "close":
		return &pb.Command{Intention: &pb.Command_CloseTreatyProposal{CloseTreatyProposal: &pb.CloseTreatyProposal{Nation: c.Nation, Number: c.Number}}}, nil
	}
	return nil, noSuchAction
}

func (c warCall) command() (*pb.Command, error) {
	return &pb.Command{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: c.Nation}}}, nil
}

func (c callToWarCall) command() (*pb.Command, error) {
	return &pb.Command{Intention: &pb.Command_AnswerCall{AnswerCall: &pb.AnswerCall{Caller: c.Caller, Enemy: c.Enemy, Join: c.Join}}}, nil
}

func (c conferenceCall) command() (*pb.Command, error) {
	has := given{"nation": c.Nation != "", "provinces": len(c.Provinces) > 0, "money": c.Money != nil, "revision": c.Revision != nil}
	answer := func(accept bool) *pb.Command {
		return &pb.Command{Intention: &pb.Command_AnswerConference{AnswerConference: &pb.AnswerConference{Accept: accept, Revision: value(c.Revision)}}}
	}
	switch c.Action {
	case "open":
		return &pb.Command{Intention: &pb.Command_OpenConference{OpenConference: &pb.OpenConference{Nation: c.Nation}}}, has.only(c.Action, "nation")
	case "demand":
		demands := &pb.SetDemands{Nation: c.Nation, Provinces: c.Provinces}
		if c.Money != nil {
			demands.Money = *c.Money
		}
		return &pb.Command{Intention: &pb.Command_SetDemands{SetDemands: demands}}, has.only(c.Action, "nation", "provinces", "money")
	case "accept":
		return answer(true), has.only(c.Action, "revision")
	case "refuse":
		return answer(false), has.only(c.Action)
	}
	return nil, noSuchAction
}

// everyone is the recipient of a message to all. It has to be said, or an agent that forgets the recipient would tell everybody
// what was meant for one.
const everyone = "everyone"

// chatAdvice says what became of a message that was not sent.
var chatAdvice = map[pb.ChatResultCode]string{
	pb.ChatResultCode_CHAT_RESULT_CODE_RATE_LIMITED:   "Too many messages at once. This one was not sent. Try again in a few seconds, with the same client_command_id.",
	pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_TEXT:   "A message must have 1 to 500 characters.",
	pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_NATION: "No player reads messages for this nation in the match.",
	pb.ChatResultCode_CHAT_RESULT_CODE_FORBIDDEN:      "The player may not write at the moment.",
	pb.ChatResultCode_CHAT_RESULT_CODE_FAILED:         "Something went wrong. Repeat the call with the same client_command_id: the message is never sent twice.",
}

func chatResultName(code pb.ChatResultCode) string {
	return enumName(code.Descriptor().Values().ByNumber(code.Number()))
}

// addChatTool adds the tool that writes to other players. It is no order: it never touches the match, and it cannot be tried,
// because all that could be said about it is in the schema.
func addChatTool(s *Server) {
	names := enumNames(pb.ChatResultCode(0).Descriptor())
	addMatchTool(s, ScopeChat, &mcp.Tool{
		Name: "send_message",
		Description: "Writes a message to the player of one nation, or to all players of the match, in the name of the player. It cannot be taken back, and the player sees it too. " +
			"It needs a client_command_id, a UUID that you choose. If you do not get an answer, repeat the call with the same one: the message is never sent twice.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(true)},
		InputSchema: arguments(map[string]any{
			matchArgument:       text("the ID of the match"),
			"client_command_id": text("a new UUID in small letters for each message, and the same one to repeat it"),
			"to":                text("the key of the nation, or " + everyone),
			"body":              text("1 to 500 characters"),
		}, matchArgument, "client_command_id", "to", "body"),
		OutputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"result", "client_command_id"}, "properties": spentSchema(map[string]any{
				"client_command_id": text("the message that this is about"),
				"result":            map[string]any{"type": "string", "enum": names, "description": "done if it was sent"},
				"advice":            text("why it was not sent"),
			}),
		},
	}, func(ctx context.Context, at seat, in messageCall) (map[string]any, error) {
		say := &pb.SendChat{Recipient: in.To, Body: in.Body}
		switch in.To {
		case "":
			return nil, problem("to must be the key of a nation, or " + everyone + ". The message was not sent.")
		case everyone:
			say.Recipient = ""
		}
		acting := Acting{Seat{at.match, at.user, at.no}, store.AgentRight{Grant: at.grant, Scopes: []string{ScopeChat}}}
		code, err := s.cfg.Orders.Say(ctx, acting, in.ClientCommandID, say)
		if spent, ok := errors.AsType[*Spent](err); ok {
			out := spent.fields()
			out["client_command_id"] = in.ClientCommandID
			return out, nil
		}
		if err != nil {
			return nil, orderProblem(err)
		}
		out := map[string]any{"client_command_id": in.ClientCommandID, "result": chatResultName(code)}
		if why := chatAdvice[code]; why != "" {
			out["advice"] = why
		}
		return out, nil
	})
}
