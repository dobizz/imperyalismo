package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// A command of an agent that would give away the land of its player, or make the nation a vassal, does not reach the match. It
// is kept outside of it as a request, and the player answers at the website, with the session of the browser. Only then does it
// run, as a command of the player. See "Ceding land" in docs/design/mcp-server.md. So the match, its state and what others see
// are the same whether an agent asks for it or not, and there is nothing that an agent could send to answer for the player.

// confirmTime is the longest that the player waits for the result of a confirmed command.
const confirmTime = 10 * time.Second

var (
	// ErrNoRequest reports a request that the player does not have, or not any more.
	ErrNoRequest = errors.New("no such request")
	// ErrAnswered reports a request that has another answer already, or ran out.
	ErrAnswered = errors.New("the request is answered or ran out")
)

// Held is the error for a command of an agent that runs only if the player confirms it.
type Held struct {
	State store.RequestState
	// Until is when a request that waits runs out. It is zero for a command that was only tried.
	Until time.Time
}

func (h *Held) Error() string { return "the command is held for the player: " + string(h.State) }

// Question is what a request asks the player, with the names of the content. It is kept as it was when the agent asked: the terms
// of a proposal never change, and neither does what a revision of a conference demands.
type Question struct {
	// Kind is "propose", "counter", "accept" or "conference".
	Kind string `json:"kind"`
	// Nation is the key of the other nation. It is empty for a conference, which may have several.
	Nation string `json:"nation,omitempty"`
	// Terms are messages TreatyTerm. The sender in them is the nation of the player.
	Terms []json.RawMessage `json:"terms,omitempty"`
	// Conference is a message PeaceConference.
	Conference json.RawMessage `json:"conference,omitempty"`
}

// hold decides whether a command of an agent may go to the match. If not, done is true, or there is an error.
func (g *Gateway) hold(
	ctx context.Context, running Match, at AgentSeat, id kernel.CommandID, c *pb.Command, payload []byte,
) (result *pb.CommandResult, done bool, err error) {
	if c.GetResign() != nil {
		return nil, false, ErrPlayerOnly // No tool can send it. This is for the day on which one could by mistake.
	}
	// The ID may be that of a request, whatever the command is now.
	switch asked, err := g.config.Store.AgentRequest(ctx, at.Match, at.User, store.CommandID(id)); {
	case err == nil:
		result, err := heldAlready(asked, id, c)
		return result, true, err
	case !errors.Is(err, store.ErrNotFound):
		return nil, false, err
	}
	seat := kernel.Seat(at.No) //nolint:gosec // The number of a seat of the match.
	gives, unsure, err := running.Cedes(ctx, seat, payload)
	switch {
	case err != nil:
		return nil, false, agentError(err)
	case unsure:
		// It accepts what is not there yet. In the match it would be refused, unless that came in the same moment, and then
		// nobody would have asked the player.
		g.config.Signals.InvalidTarget(at.Match, at.User, running.Tick())
		return commandResult(id, kernel.InvalidTarget, 0), true, nil
	case !gives:
		return nil, false, nil
	}
	if known, err := g.sameCommand(ctx, at, id, c); err != nil || known {
		return nil, false, errors.Join(err, ErrIDUsed)
	}
	// The player should not be asked for what cannot be.
	if !g.config.Limits.Preview(at.Match, seat) {
		return nil, false, g.config.Limits.later(seatKey{at.Match, seat}, BudgetDryRuns)
	}
	switch would, err := g.try(ctx, running, at, payload); {
	case err != nil:
		return nil, false, err
	case would != kernel.Accepted:
		return commandResult(id, would, 0), true, nil
	}
	question, ok, err := g.question(ctx, running, seat, c)
	switch {
	case err != nil:
		return nil, false, err
	case !ok: // It has just gone.
		return commandResult(id, kernel.InvalidTarget, 0), true, nil
	}
	asked, err := g.config.Store.AskPlayer(ctx, store.NewAgentRequest{
		Match: at.Match, User: at.User, Right: at.Right, ID: store.CommandID(id), Payload: payload, Shown: question,
	})
	switch full, tooMany := errors.AsType[*store.TooManyRequests](err); {
	case tooMany:
		return nil, false, &Spent{BudgetRequests, full.Wait}
	case errors.Is(err, store.ErrNotFound):
		return nil, false, ErrNotAllowed
	case err != nil:
		return nil, false, err
	}
	result, err = heldAlready(asked, id, c)
	return result, true, err
}

// heldAlready is the answer to a command whose ID is that of a request.
func heldAlready(asked store.AgentRequest, id kernel.CommandID, c *pb.Command) (*pb.CommandResult, error) {
	first := &pb.Command{}
	if err := proto.Unmarshal(asked.Payload, first); err != nil {
		return nil, fmt.Errorf("read a request: %w", err)
	}
	switch {
	case !proto.Equal(first, c):
		return nil, ErrIDUsed
	case asked.State == store.RequestConfirmed:
		return commandResult(id, kernel.Result(asked.Result), kernel.Tick(asked.Tick)), nil //nolint:gosec // They come from there.
	}
	return nil, &Held{State: asked.State, Until: asked.ExpiresAt}
}

// question writes down what a command that gives land away is about, from what the player sees. ok is false if that is not there.
func (g *Gateway) question(ctx context.Context, running Match, seat kernel.Seat, c *pb.Command) (_ json.RawMessage, ok bool, err error) {
	view, err := running.Look(ctx, seat)
	if err != nil {
		return nil, false, agentError(err)
	}
	var q Question
	var terms []*pb.TreatyTerm
	switch x := c.GetIntention().(type) {
	case *pb.Command_ProposeTreaty:
		q.Kind, q.Nation, terms = "propose", x.ProposeTreaty.GetNation(), x.ProposeTreaty.GetTerms()
	case *pb.Command_CounterTreaty:
		q.Kind, q.Nation, terms = "counter", x.CounterTreaty.GetNation(), x.CounterTreaty.GetTerms()
	case *pb.Command_AcceptTreaty:
		list := view.GetTreaties().GetTreaties()
		i := slices.IndexFunc(list, func(t *pb.Treaty) bool {
			return t.GetNation() == x.AcceptTreaty.GetNation() && t.GetNumber() == x.AcceptTreaty.GetNumber() && !t.GetSigned()
		})
		if i < 0 {
			return nil, false, nil
		}
		q.Kind, q.Nation = "accept", list[i].GetNation()
		for _, clause := range list[i].GetClauses() {
			terms = append(terms, clause.GetTerm())
		}
	case *pb.Command_AnswerConference:
		list := view.GetPeaceTalks().GetConferences()
		i := slices.IndexFunc(list, func(p *pb.PeaceConference) bool {
			return p.GetRevision() != 0 && p.GetRevision() == x.AnswerConference.GetRevision()
		})
		if i < 0 {
			return nil, false, nil
		}
		q.Kind = "conference"
		if q.Conference, err = protojson.Marshal(list[i]); err != nil {
			return nil, false, err
		}
	default:
		return nil, false, fmt.Errorf("%T gives land away, but nobody can ask the player about it", x)
	}
	for _, t := range terms {
		text, err := protojson.Marshal(t)
		if err != nil {
			return nil, false, err
		}
		q.Terms = append(q.Terms, text)
	}
	text, err := json.Marshal(q)
	return text, true, err
}

// Confirm runs what an agent has asked for, because the player says yes. The caller must know that it is the player, by the
// session of a browser: nothing that an agent has may lead here.
//
// The command is the one that the browser would send, with the ID of the request, so it runs once however often this is
// repeated. If the situation has changed it is refused like any other. The errors are ErrNoRequest, ErrAnswered, ErrNotHere and
// ErrNoSeat. After any other error the player can confirm again.
func (g *Gateway) Confirm(ctx context.Context, user store.UserID, request string) (*pb.CommandResult, error) {
	asked, err := g.config.Store.PlayerRequest(ctx, user, request)
	if err != nil {
		return nil, requestError(err)
	}
	running, ok := g.config.Running(asked.Match)
	if !ok {
		return nil, ErrNotHere // Then the answer can wait too.
	}
	seat, ok := seatOf(running.Seats(), user)
	if !ok {
		return nil, ErrNoSeat
	}
	if g.config.Limits.Message(asked.Match, seat) != Allowed {
		return &pb.CommandResult{Code: pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED}, nil
	}
	if asked, err = g.config.Store.AnswerRequest(ctx, user, request, true); err != nil {
		return nil, requestError(err)
	}
	if asked.State == store.RequestConfirmed {
		return &pb.CommandResult{Code: pb.CommandResultCode(asked.Result), Tick: uint32(asked.Tick)}, nil //nolint:gosec // They come from there.
	}
	c := &pb.Command{}
	if err := proto.Unmarshal(asked.Payload, c); err != nil {
		return nil, fmt.Errorf("read a request: %w", err)
	}
	c.ClientCommandId = asked.ID
	id, payload, err := EncodeCommand(c)
	if err != nil {
		return nil, fmt.Errorf("give a confirmed command: %w", err)
	}
	// The command may run even if the player closes the page now, and then the agent should learn of it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), confirmTime)
	defer cancel()
	ran, err := running.Confirm(ctx, seat, id, payload)
	switch {
	case errors.Is(err, match.ErrRefused):
		return nil, ErrNoSeat
	case err != nil:
		return nil, agentError(err)
	}
	if ran.Result != kernel.RateLimited { // The log does not have such a command.
		if err := g.config.Store.FinishRequest(ctx, asked.ID, int(ran.Result), int64(ran.Tick)); err != nil {
			return nil, err
		}
	}
	return commandResult(id, ran.Result, ran.Tick), nil
}

// Decline is the other answer to a request. Nothing happens in the match. The errors are ErrNoRequest and ErrAnswered.
func (g *Gateway) Decline(ctx context.Context, user store.UserID, request string) error {
	_, err := g.config.Store.AnswerRequest(ctx, user, request, false)
	return requestError(err)
}

func requestError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrNoRequest
	case errors.Is(err, store.ErrAnswered):
		return ErrAnswered
	}
	return err
}
