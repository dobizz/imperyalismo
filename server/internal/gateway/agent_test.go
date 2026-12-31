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
		s.wantOrder("the order", <-s.orderSoon(order), 1, codeAccepted, 2, nil)
		alice, view := s.join("alice")
		if !slices.ContainsFunc(view.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool { return p.GetArtisanTraining().GetWorkers() == 3 }) {
			t.Error("the browser does not see what the agent has ordered")
		}
		s.wantOrder("the same again", <-s.orderSoon(order), 1, codeAccepted, 0, nil)
		alice.say(order)
		alice.wantResult(1, codeAccepted, 0)
		w.want(t)
		hidden := <-s.orderSoon(train(2, s.province(2)))
		s.wantOrder("the province of bob", hidden, 2, codeInvalid, hidden.result.GetTick(), nil)
		missing := <-s.orderSoon(train(3, "atlantis"))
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
		a, b := <-one, <-two
		if a.err != nil {
			a, b, other = b, a, train(1, own)
		}
		s.wantOrder("the first", a, 1, codeAccepted, 2, nil)
		s.wantOrder("another at the same time", b, 0, 0, 0, ErrIDUsed)
		s.wantOrder("another later", <-s.orderSoon(other), 0, 0, 0, ErrIDUsed)
		if n := len(s.sources()); n != 1 {
			t.Errorf("%d commands are in the log", n)
		}
		// The browser has used one too.
		alice, _ := s.join("alice")
		alice.say(train(2, own))
		alice.result()
		s.wantOrder("the same as the browser", <-s.orderSoon(train(2, own)), 2, codeAccepted, 0, nil)
		s.wantOrder("another than the browser", <-s.orderSoon(train(2, "atlantis")), 0, 0, 0, ErrIDUsed)
		// What bob has used is as new to alice as what nobody has.
		bob, _ := s.join("bob")
		bob.say(train(3, s.province(2)))
		bob.result()
		used := <-s.orderSoon(train(3, own))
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
		s.wantOrder("without a grant", <-s.orderSoon(train(1, own)), 0, 0, 0, ErrNotAllowed)
		id, payload, _ := EncodeCommand(train(2, own).GetCommand())
		s.log.stored = append(s.log.stored, store.Command{Seat: 1, ID: store.CommandID(id), Payload: payload})
		s.wantOrder("forgotten", <-s.orderSoon(train(2, own)), 0, 0, 0, ErrForgotten)
		s.wantOrder("another than the forgotten one", <-s.orderSoon(train(2, "atlantis")), 0, 0, 0, ErrIDUsed)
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

// However often an agent calls, the player at the browser can still give orders, and the socket stays open.
func TestAnAgentLeavesRoomForTheBrowser(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		own := s.province(1)
		s.wantOrder("before", <-s.orderSoon(train(1, own)), 1, codeAccepted, 2, nil)
		time.Sleep(time.Minute)
		allowed := 0
		for range 10 * messageBurst {
			result, err := s.gateway.Order(t.Context(), aliceAgent, train(1, own).GetCommand()) // It answers at once.
			if err != nil {
				t.Fatal(err)
			}
			if result.GetCode() == codeAccepted {
				allowed++
			}
		}
		if allowed != messageBurst/2 {
			t.Errorf("%d of the orders were allowed", allowed)
		}
		s.wantOrder("too many", <-s.orderSoon(train(2, own)), 2, codeRateLimited, 0, nil)
		p, _ := s.join("alice") // Its Hello costs one.
		for range messageBurst/2 - 1 {
			p.say(train(1, own))
			p.wantResult(1, codeAccepted, 0)
		}
		s.wantOrder("while the browser uses the rest", <-s.orderSoon(train(2, own)), 2, codeRateLimited, 0, nil)
		_ = p.conn.CloseNow()
		time.Sleep(messageEvery * messageBurst)
		later := <-s.orderSoon(train(2, own))
		s.wantOrder("the refused one, later", later, 2, codeAccepted, later.result.GetTick(), nil)
	})
}

func TestAgentLimit(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	spendMessages(t, l, messageBurst/2, Allowed)
	if l.Agent(matchID, 1) {
		t.Error("the agent takes what is left for the browser")
	}
	pass(messageEvery)
	if !l.Agent(matchID, 1) || l.Agent(matchID, 1) {
		t.Error("the agent does not get exactly the one that came back")
	}
	if !l.Agent(matchID, 2) {
		t.Error("another seat pays for it")
	}
	spendMessages(t, l, messageBurst/2, Allowed)
	spendMessages(t, l, excessBurst, Limited) // The agent never spends any of these.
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
		want("too many tries", nameless, codeRateLimited)
		time.Sleep(previewEvery)
		want("a second later", nameless, codeAccepted)
		time.Sleep(time.Minute)
		for s.gateway.config.Limits.Agent(matchID, 1) {
		}
		want("too many orders", nameless, codeRateLimited)
		time.Sleep(time.Minute)

		order := <-s.orderSoon(train(1, s.province(1)))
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
		if got, err := s.try(train(1, "x")); err != nil || got != codeRateLimited {
			t.Errorf("the second try: %v, %v", got, err)
		}
		close(m.hold)
		if err := <-done; !errors.Is(err, match.ErrPanic) {
			t.Errorf("a try that fails: %v", err)
		}
		if len(s.gateway.previews) != 0 {
			t.Error("a try still has its place")
		}
	})
}
