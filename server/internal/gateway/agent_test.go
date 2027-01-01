package gateway

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const (
	codeAccepted    = pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED
	codeRateLimited = pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED
	codeInvalid     = pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET
)

// aliceAgent is the seat of alice, for her agent.
var aliceAgent = AgentSeat{Match: matchID, User: "alice", No: 1, Right: store.AgentRight{Grant: "grant", Scopes: []string{"game:economy"}}}

type agentAnswer struct {
	result *pb.CommandResult
	err    error
}

// orderSoon gives an order of the agent of alice without waiting for the result.
func (s *site) orderSoon(m *pb.ClientMessage) <-chan agentAnswer {
	got := make(chan agentAnswer, 1)
	go func() {
		result, err := s.gateway.Order(s.t.Context(), aliceAgent, m.GetCommand())
		got <- agentAnswer{result, err}
	}()
	return got
}

// order gives an order of an agent and waits for the result. The limit is on the clock of the bubble, which the match would move for
// ever.
func (s *site) order(m *pb.ClientMessage) agentAnswer {
	s.t.Helper()
	return wait.Receive(s.t, time.Minute, "the answer to the order "+m.GetCommand().GetClientCommandId(), s.orderSoon(m))
}

// wantSpent checks that an error says that a budget is used up, and that the wait for it is as long as it takes.
func (s *site) wantSpent(when string, err error, budget Budget, wait time.Duration) {
	s.t.Helper()
	if spent, ok := errors.AsType[*Spent](err); !ok || *spent != (Spent{budget, wait}) {
		s.t.Errorf("%s: %+v, want %s and %v", when, err, budget, wait)
	}
}

// useUp leaves nothing of a budget for the agents of alice.
func (s *site) useUp(budget Budget) {
	s.t.Helper()
	wait.UseUp(s.t, "the budget for "+string(budget), func() bool { return s.gateway.config.Limits.Agent(matchID, 1, budget) == nil })
}

// rest fills all buckets, as if nobody had done anything for long.
func (s *site) rest() {
	l := s.gateway.config.Limits
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.seats)
}

func (s *site) wantOrder(when string, got agentAnswer, n int, code pb.CommandResultCode, tick uint32, err error) {
	s.t.Helper()
	var want *pb.CommandResult
	if err == nil {
		want = &pb.CommandResult{ClientCommandId: commandID(n), Code: code, Tick: tick}
	}
	if !errors.Is(got.err, err) || !proto.Equal(got.result, want) {
		s.t.Errorf("%s: %v, %v, want %v, %v", when, got.result, got.err, want, err)
	}
}

func (s *site) sources() (all []store.Source) {
	s.log.mu.Lock()
	defer s.log.mu.Unlock()
	for _, c := range s.log.stored {
		all = append(all, c.Source)
	}
	return all
}

// The browser of the player sees what the agent has ordered as soon as the agent knows the result, and either may repeat the
// command.
func TestAnAgentOrdersLikeASocket(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		w := &watcher{}
		s.gateway.config.Signals = w
		order := train(1, s.province(1))
		order.GetCommand().GetTrainWorkers().Artisans = 3
		s.wantOrder("the order", s.order(order), 1, codeAccepted, 2, nil)
		alice, view := s.join("alice")
		if !slices.ContainsFunc(view.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool { return p.GetArtisanTraining().GetWorkers() == 3 }) {
			t.Error("the browser does not see what the agent has ordered")
		}
		s.wantOrder("the same again", s.order(order), 1, codeAccepted, 0, nil)
		alice.say(order)
		alice.wantResult(1, codeAccepted, 0)
		w.want(t)
		hidden := s.order(train(2, s.province(2)))
		s.wantOrder("the province of bob", hidden, 2, codeInvalid, hidden.result.GetTick(), nil)
		missing := s.order(train(3, "atlantis"))
		s.wantOrder("no province", missing, 3, codeInvalid, missing.result.GetTick(), nil)
		w.want(t, "invalid target match-1 alice", "invalid target match-1 alice")
		if got := s.sources(); !slices.Equal(got, []store.Source{store.SourceMCP, store.SourceMCP, store.SourceMCP}) {
			t.Errorf("the log has commands from %v", got)
		}
	})
}

// An ID belongs to the first command that a seat has given with it. It says nothing about the IDs of others.
func TestAnIDIsForOneOrder(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		own := s.province(1)
		other := train(1, own)
		other.GetCommand().GetTrainWorkers().Artisans = 3
		// At once: one of them is in the log first, and the other one is refused.
		one, two := s.orderSoon(train(1, own)), s.orderSoon(other)
		a, b := wait.Receive(t, time.Minute, "the answer to the one order", one), wait.Receive(t, time.Minute, "the answer to the other one", two)
		if a.err != nil {
			a, b, other = b, a, train(1, own)
		}
		s.wantOrder("the first", a, 1, codeAccepted, 2, nil)
		s.wantOrder("another at the same time", b, 0, 0, 0, ErrIDUsed)
		s.wantOrder("another later", s.order(other), 0, 0, 0, ErrIDUsed)
		if n := len(s.sources()); n != 1 {
			t.Errorf("%d commands are in the log", n)
		}
		// The browser has used one too.
		alice, _ := s.join("alice")
		alice.say(train(2, own))
		alice.result()
		s.wantOrder("the same as the browser", s.order(train(2, own)), 2, codeAccepted, 0, nil)
		s.wantOrder("another than the browser", s.order(train(2, "atlantis")), 0, 0, 0, ErrIDUsed)
		// What bob has used is as new to alice as what nobody has.
		bob, _ := s.join("bob")
		bob.say(train(3, s.province(2)))
		bob.result()
		s.rest()
		used := s.order(train(3, own))
		s.wantOrder("an ID of bob", used, 3, codeAccepted, used.result.GetTick(), nil)
		if used.result.GetTick() == 0 {
			t.Error("an ID that bob has used looks like a repetition")
		}

		s.store.set(func() { s.store.err = errors.New("no database") })
		if _, err := s.gateway.Order(t.Context(), aliceAgent, train(1, own).GetCommand()); err == nil || errors.Is(err, ErrIDUsed) {
			t.Errorf("without the log: %v", err)
		}
		s.store.set(func() { s.store.err = nil })
		s.log.mu.Lock()
		s.log.stored[0].Payload = []byte{0xff}
		s.log.mu.Unlock()
		if _, err := s.gateway.Order(t.Context(), aliceAgent, train(1, own).GetCommand()); err == nil || errors.Is(err, ErrIDUsed) {
			t.Errorf("a command that cannot be read: %v", err)
		}
	})
}

// The log takes no command of a grant that does not count, and none with an ID that it knows and the match has forgotten.
func TestTheLogRefusesAnOrder(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		own := s.province(1)
		s.log.refuse = true
		s.wantOrder("without a grant", s.order(train(1, own)), 0, 0, 0, ErrNotAllowed)
		id, payload, _ := EncodeCommand(train(2, own).GetCommand())
		s.log.stored = append(s.log.stored, store.Command{Seat: 1, ID: store.CommandID(id), Payload: payload})
		s.wantOrder("forgotten", s.order(train(2, own)), 0, 0, 0, ErrForgotten)
		s.wantOrder("another than the forgotten one", s.order(train(2, "atlantis")), 0, 0, 0, ErrIDUsed)
		s.log.refuse = false
	})
}

func TestOrdersThatDoNotReachTheMatch(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		give := func(when string, at AgentSeat, m *pb.ClientMessage, want error) {
			t.Helper()
			_, err := s.gateway.Order(t.Context(), at, m.GetCommand())
			_, tried := s.gateway.Try(t.Context(), at, m.GetCommand())
			if !errors.Is(err, want) || !errors.Is(tried, want) && !errors.Is(want, ErrCommandID) {
				t.Errorf("%s: %v and %v, want %v", when, err, tried, want)
			}
		}
		good := train(1, s.province(1))
		elsewhere, stranger, moved := aliceAgent, aliceAgent, aliceAgent
		elsewhere.Match, stranger.User, moved.No = "match-2", "carol", 2
		give("another match", elsewhere, good, ErrNotHere)
		give("a player without a seat", stranger, good, ErrNoSeat)
		give("the seat of another player", moved, good, ErrNoSeat)
		for _, id := range []string{"", "7", "00000000-0000-4000-8000-00000000000G", "00000000-0000-4000-8000-00000000000A"} {
			m := train(1, s.province(1))
			m.GetCommand().ClientCommandId = id
			give("the ID "+id, aliceAgent, m, ErrCommandID)
			s.rest()
		}
		// Once the budget is used up nothing else is looked at, or the log of the player would get an entry that nobody has paid for.
		s.useUp(BudgetActions)
		for _, id := range []string{"", "7", FormatCommandID(kernel.CommandID{9})} {
			c := &pb.Command{ClientCommandId: id}
			_, err := s.gateway.Order(t.Context(), aliceAgent, c)
			s.wantSpent("an order with the ID "+id, err, BudgetActions, actionEvery)
			_, err = s.gateway.Try(t.Context(), aliceAgent, c)
			s.wantSpent("a try with the ID "+id, err, BudgetActions, actionEvery)
			_, err = s.gateway.Say(t.Context(), aliceAgent, id, &pb.SendChat{Body: "hello"})
			s.wantSpent("a message with the ID "+id, err, BudgetActions, actionEvery)
		}
		if len(s.sources()) > 0 {
			t.Error("a command is in the log")
		}
		for err, want := range map[error]error{
			match.ErrGameOver: ErrNoSeat, match.ErrNoView: ErrNotHere, match.ErrStopped: ErrNotHere, context.Canceled: context.Canceled,
		} {
			if got := agentError(fmt.Errorf("context: %w", err)); !errors.Is(got, want) {
				t.Errorf("%v becomes %v, want %v", err, got, want)
			}
		}
	})
}

func (s *site) try(m *pb.ClientMessage) (pb.CommandResultCode, error) {
	result, err := s.gateway.Try(s.t.Context(), aliceAgent, m.GetCommand())
	if result.GetTick() != 0 || result.GetClientCommandId() != "" {
		s.t.Errorf("a try tells more than the result: %v", result)
	}
	return result.GetCode(), err
}

// A try is as dear as an order and more, and one that looks for targets leaves the same sign.
func TestTriesCost(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		w := &watcher{}
		s.gateway.config.Signals = w
		want := func(when string, m *pb.ClientMessage, code pb.CommandResultCode) {
			t.Helper()
			if got, err := s.try(m); err != nil || got != code {
				t.Errorf("%s: %v, %v, want %v", when, got, err, code)
			}
		}
		nameless := train(1, s.province(1))
		nameless.GetCommand().ClientCommandId = ""
		want("possible", nameless, codeAccepted)
		want("the province of bob", train(1, s.province(2)), codeInvalid)
		want("no province", train(1, "atlantis"), codeInvalid)
		w.want(t, "invalid target match-1 alice", "invalid target match-1 alice")
		_, err := s.try(nameless)
		s.wantSpent("too many tries", err, BudgetDryRuns, previewEvery)
		time.Sleep(previewEvery)
		want("a second later", nameless, codeAccepted)
		time.Sleep(time.Minute)
		s.useUp(BudgetActions)
		_, err = s.try(nameless)
		s.wantSpent("too many orders", err, BudgetActions, actionEvery)
		time.Sleep(time.Minute)

		order := s.order(train(1, s.province(1)))
		s.wantOrder("tries have used no ID", order, 1, codeAccepted, order.result.GetTick(), nil)
		if order.result.GetTick() == 0 {
			t.Error("a try has used the ID")
		}
		if got := s.sources(); len(got) != 1 {
			t.Errorf("tries are in the log: %v", got)
		}
	})
}

// slowTries is a match whose tries wait until hold is closed, or fail.
type slowTries struct {
	*fakeRunning
	hold chan struct{}
	err  error
}

func (m slowTries) Try(context.Context, kernel.Seat, []byte) (kernel.Result, error) {
	// Ends without a limit: the test closes hold, in a bubble.
	<-m.hold
	return kernel.Accepted, m.err
}

// A seat has one try or preview at a time.
func TestOneTryAtATime(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		m := slowTries{s.match, make(chan struct{}), match.ErrPanic}
		s.gateway.config.Running = func(store.MatchID) (Match, bool) { return m, true }
		done := make(chan error)
		go func() { _, err := s.try(train(1, "x")); done <- err }()
		synctest.Wait()
		_, err := s.try(train(1, "x"))
		s.wantSpent("the second try", err, BudgetDryRuns, time.Second)
		close(m.hold)
		if err := wait.Receive(t, time.Minute, "the try to end", done); !errors.Is(err, match.ErrPanic) {
			t.Errorf("a try that fails: %v", err)
		}
		if len(s.gateway.previews) != 0 {
			t.Error("a try still has its place")
		}
	})
}
