package main

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// newAgents returns the page where players let AI agents play, and the endpoint for these agents. The endpoint is nil while
// MCP_URL is not set. One that is only half configured is an error.
//
// Neither may know the payments, see "Fairness guard" in docs/design/monetization.md. So they get only the answer to the one
// question that they have. The endpoint gets the views of the matches of a host, the way that the commands of browsers
// take, and the catalogue that browsers get.
func newAgents(cfg config.Config, s *store.Store, host *match.Host, sockets *gateway.Gateway, limits *gateway.Limits, record *mcpserver.CallLog, metrics *telemetry.Agents, catalogue []byte, gate httpapi.Gate, logger *slog.Logger) (*httpapi.Agents, *mcpserver.Server, error) {
	entitlements := billing.NewEntitlements(s)
	hasAccess := func(ctx context.Context, user store.UserID, now time.Time) (bool, error) {
		return entitlements.Has(ctx, user, billing.MCPAccess, now)
	}
	page := httpapi.NewAgents(httpapi.AgentsConfig{
		Store: s, Gate: gate, Address: cfg.MCPURL, Client: mcpserver.DefaultClient, Scopes: mcpserver.Scopes(), HasAccess: hasAccess, Logger: logger,
		Confirm: func(ctx context.Context, user store.UserID, request string) (string, error) {
			result, err := sockets.Confirm(ctx, user, request)
			return strings.ToLower(strings.TrimPrefix(result.GetCode().String(), "COMMAND_RESULT_CODE_")), answerError(err)
		},
		Decline: func(ctx context.Context, user store.UserID, request string) error {
			return answerError(sockets.Decline(ctx, user, request))
		},
		MayReadLog: limits.ReadLog,
		Budgets: func(id store.MatchID, user store.UserID) []httpapi.AgentBudget {
			return budgetsOf(host.Match, limits, id, user)
		},
	})
	if cfg.MCPURL == "" {
		return page, nil, nil
	}
	endpoint, err := mcpserver.New(mcpserver.Config{
		URL: cfg.MCPURL, Issuer: cfg.OIDCIssuer, PublicURL: cfg.PublicURL, Players: s, Grants: s, HasAccess: hasAccess, Logger: logger,
		Views: agentViews{running: host.Match, visits: s}, Orders: agentOrders{sockets}, Chats: agentOrders{sockets}, Catalogue: catalogue,
		Budgets: agentBudgets{limits, sockets}, Log: record, Metrics: metrics,
	})
	if err != nil {
		return nil, nil, err
	}
	logger.Info("agent access is on", "address", cfg.MCPURL)
	return page, endpoint, nil
}

// budgetsOf returns what the agents of a player may still do now in a match, or nil if it does not run here: the budgets are in the
// memory of the server that runs it.
func budgetsOf(match func(store.MatchID) (*match.Running, bool), limits *gateway.Limits, id store.MatchID, user store.UserID) []httpapi.AgentBudget {
	running, ok := match(id)
	if !ok {
		return nil
	}
	for _, s := range running.Seats() {
		if s.User != user || s.Controller != store.ControllerHuman {
			continue
		}
		var budgets []httpapi.AgentBudget
		for _, left := range limits.AgentsLeft(id, kernel.Seat(s.No)) { //nolint:gosec // The database allows 1 to 16.
			budgets = append(budgets, httpapi.AgentBudget{Budget: string(left.Budget), Left: left.Left, Most: left.Most, Full: int(math.Ceil(left.Full.Seconds()))})
		}
		return budgets
	}
	return nil
}

// agentBudgets counts the calls of agents in the limits of the seats.
type agentBudgets struct {
	*gateway.Limits
	gateway *gateway.Gateway
}

func (b agentBudgets) Read(match store.MatchID, seat int) error {
	return orderError(b.gateway.Read(match, seat))
}

// answerError translates why the player could not answer a request of an agent.
func answerError(err error) error {
	for _, e := range [][2]error{
		{gateway.ErrNoRequest, store.ErrNotFound},
		{gateway.ErrNoSeat, store.ErrNotFound},
		{gateway.ErrAnswered, store.ErrAnswered},
		{gateway.ErrNotHere, httpapi.ErrNotRunning},
	} {
		if errors.Is(err, e[0]) {
			return e[1]
		}
	}
	return err
}

// agentViews shows agents what the browser of their player would get, from the matches that run on this server.
type agentViews struct {
	running func(store.MatchID) (*match.Running, bool)
	visits  interface {
		LastVisit(ctx context.Context, match store.MatchID, user store.UserID) (store.Visit, error)
	}
}

// at returns the running match and the seat. The seats of the match are asked again after the database, as for a browser: a
// player who has just lost the seat has none, whatever the grant says.
func (v agentViews) at(at mcpserver.Seat) (*match.Running, kernel.Seat, error) {
	running, ok := v.running(at.Match)
	if !ok {
		return nil, 0, mcpserver.ErrNotRunning
	}
	for _, s := range running.Seats() {
		if at.User != "" && s.No == at.No && s.User == at.User && s.Controller == store.ControllerHuman {
			return running, kernel.Seat(s.No), nil //nolint:gosec // The database allows 1 to 16.
		}
	}
	return nil, 0, mcpserver.ErrNoSeat
}

func (v agentViews) View(ctx context.Context, at mcpserver.Seat) (*pb.ViewSnapshot, error) {
	running, seat, err := v.at(at)
	if err != nil {
		return nil, err
	}
	view, err := running.Look(ctx, seat)
	return view, viewError(err)
}

func (v agentViews) Report(ctx context.Context, at mcpserver.Seat, after uint32) (*pb.AwayReport, error) {
	running, seat, err := v.at(at)
	if err != nil {
		return nil, err
	}
	visit, err := v.visits.LastVisit(ctx, at.Match, at.User)
	if errors.Is(err, store.ErrNotFound) {
		return nil, mcpserver.ErrNoSeat
	}
	if err != nil {
		return nil, err
	}
	report, err := running.ReportSince(ctx, seat, kernel.Tick(visit.Joined), kernel.Tick(after))
	return report, viewError(err)
}

// viewError says for the endpoint why a match shows nothing.
func viewError(err error) error {
	switch {
	case errors.Is(err, match.ErrGameOver):
		return mcpserver.ErrNoSeat
	case errors.Is(err, match.ErrNoView), errors.Is(err, match.ErrStopped):
		return mcpserver.ErrNotRunning
	}
	return err
}

// agentOrders gives the commands of agents to the gateway, which takes those of browsers too.
type agentOrders struct{ gateway *gateway.Gateway }

func (o agentOrders) Order(ctx context.Context, at mcpserver.Acting, command *pb.Command) (*pb.CommandResult, error) {
	result, err := o.gateway.Order(ctx, agentSeat(at), command)
	return result, orderError(err)
}

func (o agentOrders) Try(ctx context.Context, at mcpserver.Acting, command *pb.Command) (*pb.CommandResult, error) {
	result, err := o.gateway.Try(ctx, agentSeat(at), command)
	return result, orderError(err)
}

func (o agentOrders) Say(ctx context.Context, at mcpserver.Acting, id string, say *pb.SendChat) (pb.ChatResultCode, error) {
	code, err := o.gateway.Say(ctx, agentSeat(at), id, say)
	return code, orderError(err)
}

// Talk returns what the browser of the player gets of the chat.
func (o agentOrders) Talk(ctx context.Context, at mcpserver.Seat) (mcpserver.Talk, error) {
	talk, err := o.gateway.Talk(ctx, gateway.AgentSeat{Match: at.Match, User: at.User, No: at.No})
	writers := make([]mcpserver.Writer, len(talk.Writers))
	for i, w := range talk.Writers {
		writers[i] = mcpserver.Writer(w)
	}
	return mcpserver.Talk{Nation: talk.Nation, History: talk.History, Writers: writers}, orderError(err)
}

func agentSeat(at mcpserver.Acting) gateway.AgentSeat {
	return gateway.AgentSeat{Match: at.Match, User: at.User, No: at.No, Right: at.Right}
}

// orderError says for the endpoint why the gateway did not take a command.
func orderError(err error) error {
	if held, ok := errors.AsType[*gateway.Held](err); ok {
		return &mcpserver.Held{State: string(held.State), Until: held.Until}
	}
	if spent, ok := errors.AsType[*gateway.Spent](err); ok {
		return &mcpserver.Spent{Budget: string(spent.Budget), Wait: spent.Wait}
	}
	switch {
	case errors.Is(err, gateway.ErrNoSeat), errors.Is(err, gateway.ErrNotAllowed):
		return mcpserver.ErrNoSeat
	case errors.Is(err, gateway.ErrNotHere):
		return mcpserver.ErrNotRunning
	case errors.Is(err, gateway.ErrCommandID):
		return mcpserver.ErrCommandID
	case errors.Is(err, gateway.ErrIDUsed):
		return mcpserver.ErrIDUsed
	case errors.Is(err, gateway.ErrForgotten):
		return mcpserver.ErrForgotten
	}
	return err
}
