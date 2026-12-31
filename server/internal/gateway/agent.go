package gateway

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// An agent of a player gives the same commands as the browser, in the same messages. It has no socket, so each command comes by
// itself and waits here for its result. The limits, the way into the match and into its log, the results and the signals are
// those of a socket. What an agent may do at all was checked by internal/mcpserver.

var (
	// ErrNotHere reports a match that this server does not run.
	ErrNotHere = errors.New("the match does not run here")
	// ErrNoSeat reports a seat that the player does not control any more, or whose game is over.
	ErrNoSeat = errors.New("the player does not control the seat")
	// ErrNotAllowed reports an agent whose grant does not count any more. The command never runs.
	ErrNotAllowed = errors.New("the grant of the agent does not count any more")
	// ErrIDUsed reports an ID that the seat has used for another command. That one stays as it is, and the new one never runs.
	ErrIDUsed = errors.New("the ID belongs to another command")
	// ErrForgotten reports a command that was given so long ago that its result is forgotten.
	ErrForgotten = errors.New("the result of the command is forgotten")
	// ErrPlayerOnly reports a command that no agent can give, not even with the consent of the player.
	ErrPlayerOnly = errors.New("only the player can give the command")
)

// AgentSeat is the seat for which an agent gives a command, and why it may.
type AgentSeat struct {
	Match store.MatchID
	User  store.UserID
	No    int
	Right store.AgentRight
}

// find returns the match and the seat, which the player must still control.
func (g *Gateway) find(at AgentSeat) (Match, kernel.Seat, error) {
	running, ok := g.config.Running(at.Match)
	if !ok {
		return nil, 0, ErrNotHere
	}
	seat, ok := seatOf(running.Seats(), at.User)
	if !ok || int(seat) != at.No {
		return nil, 0, ErrNoSeat
	}
	return running, seat, nil
}

// Read takes a token for something that an agent reads in a match, also if the match does not run here. It returns a *Spent if there
// is none.
func (g *Gateway) Read(id store.MatchID, no int) error {
	return g.config.Limits.Agent(id, kernel.Seat(no), BudgetReads) //nolint:gosec // The number of a seat of the match.
}

// Order gives the match a command of an agent and waits for the result, which is the one that a browser would get, and comes no
// sooner. Repeating a command with the same ID returns the first result instead of acting twice, for as long as the log has the
// command and the match remembers the result, also after a restart of the server. Besides the errors above it returns
// ErrCommandID, and a *Spent if the command was not given because a budget of the seat is used up. After any other error the
// command may still run, and repeating it tells.
//
// A command that gives away the land of the player does not run. It waits for the player, and the error is a *Held.
func (g *Gateway) Order(ctx context.Context, at AgentSeat, c *pb.Command) (*pb.CommandResult, error) {
	running, seat, err := g.find(at)
	if err != nil {
		return nil, err
	}
	// First, so that even what is malformed costs a token, as for a socket, and nothing gets into the log of the player for free.
	if err := g.config.Limits.Agent(at.Match, seat, BudgetActions); err != nil {
		return nil, err
	}
	id, payload, err := EncodeCommand(c)
	if err != nil {
		return nil, err
	}
	if result, done, err := g.hold(ctx, running, at, id, c, payload); done || err != nil {
		return result, err
	}
	ran, err := running.Order(ctx, seat, at.Right, id, payload)
	switch {
	case errors.Is(err, match.ErrRefused):
		return nil, g.whyRefused(ctx, at, id, c)
	case err != nil:
		return nil, agentError(err)
	}
	if ran.Result == kernel.RateLimited { // Too many commands of the seat wait in the match. The log does not have this one.
		return nil, g.config.Limits.later(seatKey{at.Match, seat}, BudgetActions)
	}
	// Two calls with the same ID may have come at once, so this can be known only now, when the first one is in the log.
	if _, err := g.sameCommand(ctx, at, id, c); err != nil {
		return nil, err
	}
	if ran.Result == kernel.InvalidTarget {
		g.config.Signals.InvalidTarget(at.Match, at.User, running.Tick())
	}
	return commandResult(id, ran.Result, ran.Tick), nil
}

// whyRefused says why the log did not take a command.
func (g *Gateway) whyRefused(ctx context.Context, at AgentSeat, id kernel.CommandID, c *pb.Command) error {
	known, err := g.sameCommand(ctx, at, id, c)
	switch {
	case err != nil:
		return err
	case known:
		return ErrForgotten
	}
	return ErrNotAllowed
}

// sameCommand reports whether the log has a command with this ID, and returns ErrIDUsed if that is another one.
func (g *Gateway) sameCommand(ctx context.Context, at AgentSeat, id kernel.CommandID, c *pb.Command) (bool, error) {
	logged, err := g.config.Store.CommandWithID(ctx, at.Match, at.No, store.CommandID(id))
	switch {
	case errors.Is(err, store.ErrNotFound): // It never got there, or a match without an end has removed it after months.
		return false, nil
	case err != nil:
		return false, fmt.Errorf("compare with the command log: %w", err)
	}
	first := &pb.Command{}
	if err := proto.Unmarshal(logged.Payload, first); err != nil {
		return false, fmt.Errorf("read the command log: %w", err)
	}
	if !proto.Equal(first, c) {
		return true, ErrIDUsed
	}
	return true, nil
}

// Try says what would become of a command of an agent if it ran now. Nothing happens, and the ID of the command does not matter.
// It costs what an order costs and a preview of the standing orders too, because it is the same work. The error is a *Spent if
// the seat has to wait for that, and a *Held if the match would accept the command, but it has to wait for the player.
func (g *Gateway) Try(ctx context.Context, at AgentSeat, c *pb.Command) (*pb.CommandResult, error) {
	running, seat, err := g.find(at)
	if err != nil {
		return nil, err
	}
	if err := g.config.Limits.Agent(at.Match, seat, BudgetDryRuns); err != nil {
		return nil, err
	}
	_, payload, err := EncodeCommand(&pb.Command{ClientCommandId: FormatCommandID(kernel.CommandID{}), Intention: c.GetIntention()})
	if err != nil {
		return nil, err
	}
	gives, _, err := running.Cedes(ctx, seat, payload)
	if err != nil {
		return nil, agentError(err)
	}
	result, err := g.try(ctx, running, at, payload)
	if err != nil {
		return nil, err
	}
	if gives && result == kernel.Accepted {
		return nil, &Held{State: store.RequestWaiting}
	}
	return &pb.CommandResult{Code: pb.CommandResultCode(result)}, nil // The numbers are the same.
}

// try is Try for a payload, once the seat has paid for it.
func (g *Gateway) try(ctx context.Context, running Match, at AgentSeat, payload []byte) (kernel.Result, error) {
	seat := kernel.Seat(at.No) //nolint:gosec // The number of a seat of the match.
	key := seatKey{at.Match, seat}
	if !g.beginPreview(key) {
		return 0, g.config.Limits.later(key, BudgetDryRuns)
	}
	defer g.endPreview(key)
	result, err := running.Try(ctx, seat, payload)
	if err != nil {
		return 0, agentError(err)
	}
	if result == kernel.InvalidTarget { // Or an agent could look for hidden targets without a trace.
		g.config.Signals.InvalidTarget(at.Match, at.User, running.Tick())
	}
	return result, nil
}

func agentError(err error) error {
	switch {
	case errors.Is(err, match.ErrGameOver):
		return ErrNoSeat
	case errors.Is(err, match.ErrNoView), errors.Is(err, match.ErrStopped):
		return ErrNotHere
	}
	return err
}
