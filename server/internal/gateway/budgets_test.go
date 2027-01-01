package gateway

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// within checks that what was allowed, by its times in order, is never more than a bucket gives in any window, however long.
func within(t *testing.T, what string, times []time.Time, r rate) {
	t.Helper()
	for i := range times {
		for j := i; j < len(times); j++ {
			if most := r.burst + int(times[j].Sub(times[i])/r.every); j-i+1 > most {
				t.Fatalf("%s: %d in %v, and a browser alone can have %d", what, j-i+1, times[j].Sub(times[i]), most)
			}
		}
	}
}

// The check of task P12-08. The browser and the agents of a seat do whatever they like, in any order and at any pace. Together they
// never get more than a browser alone could, of messages, chat and previews, in any window of time. The agents alone never get more
// than their own budgets, and they never take what they have to leave for the browser.
func TestBrowserAndAgentsShareOneBudget(t *testing.T) {
	t.Parallel()
	for seed := range uint64(60) {
		rng := rand.New(rand.NewPCG(seed, 1208)) //nolint:gosec // A repeatable test.
		now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		l := NewLimits(func() time.Time { return now })
		var messages, chats, previews, reads, actions, agentChats []time.Time
		note := func(lists ...*[]time.Time) {
			for _, list := range lists {
				*list = append(*list, now)
			}
		}
		browser, pace := rng.IntN(101), []time.Duration{0, time.Millisecond, 30 * time.Millisecond, 700 * time.Millisecond}[rng.IntN(4)]
		for range 700 {
			if rng.IntN(4) == 0 {
				now = now.Add(time.Duration(rng.Int64N(int64(pace) + 1)))
			}
			if rng.IntN(200) == 0 {
				now = now.Add(time.Duration(rng.Int64N(int64(20 * time.Second))))
			}
			if rng.IntN(100) < browser {
				if l.Message(matchID, 1) != Allowed {
					continue
				}
				note(&messages)
				switch rng.IntN(3) {
				case 0:
					if l.Chat(matchID, 1) {
						note(&chats)
					}
				case 1:
					if l.Preview(matchID, 1) {
						note(&previews)
					}
				}
				continue
			}
			what := []Budget{BudgetReads, BudgetActions, BudgetChat, BudgetDryRuns}[rng.IntN(4)]
			s := l.seat(aliceSeat)
			before, room, talk := *s, messageRate.left(s.messages, now), chatRate.left(s.chats, now)
			err := l.Agent(matchID, 1, what)
			if spent, ok := errors.AsType[*Spent](err); ok {
				if *s != before {
					t.Fatal("a refused call costs something")
				}
				// The time is true: not a moment before, and then for certain.
				at := now
				now = at.Add(spent.Wait - 1)
				early := l.Agent(matchID, 1, what)
				now = at.Add(spent.Wait)
				if late := l.Agent(matchID, 1, what); early == nil || late != nil {
					t.Fatalf("%s should wait %v: just before %v, then %v", what, spent.Wait, early, late)
				}
				err = nil
				room, talk = messageBurst, chatBurst // It is another time now.
			}
			if err != nil {
				t.Fatal(err)
			}
			switch what {
			case BudgetReads:
				note(&reads)
				continue
			case BudgetChat:
				note(&chats, &agentChats)
			case BudgetDryRuns:
				note(&previews)
			}
			note(&messages, &actions)
			if room <= messageBurst/2 || what == BudgetChat && talk <= 2 {
				t.Fatalf("the agent takes one of %d messages and %d for the chat, which are for the browser", room, talk)
			}
		}
		within(t, "messages", messages, messageRate)
		within(t, "chat", chats, chatRate)
		within(t, "previews", previews, previewRate)
		within(t, "reads", reads, readRate)
		within(t, "actions of agents", actions, actionRate)
		within(t, "chat of agents", agentChats, agentChat)
	}
}

// The same with a real socket, two agents and a match, all as fast as they can. The log of the match says how much it took.
func TestAFloodOfAgentsIsNoFasterThanABrowser(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		own := s.province(1)
		start := time.Now()
		var agents sync.WaitGroup
		refused := [2]int{}
		for i := range refused {
			agents.Go(func() {
				at := aliceAgent
				at.Right.Grant = fmt.Sprintf("grant %d", i)
				for n := 0; time.Since(start) < 30*time.Second; n++ {
					_, err := s.gateway.Order(t.Context(), at, train(10_000*(i+1)+n, own).GetCommand())
					if _, ok := errors.AsType[*Spent](err); ok {
						refused[i]++
						time.Sleep(20 * time.Millisecond)
					} else if err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		time.Sleep(10 * time.Second)
		// In the middle of it the browser opens and gives as many orders at once as agents have to leave.
		alice, _ := s.join("alice")
		for n := range messageBurst/2 - 5 {
			alice.say(train(1+n, own))
			if got := alice.result(); got.GetCode() != codeAccepted {
				t.Errorf("order %d of the browser: %v", n, got)
			}
		}
		wait.Done(t, time.Minute, "the agents to end their orders", agents.Wait)
		fromAgents, fromBrowser := 0, 0
		for _, source := range s.sources() {
			if source == store.SourceMCP {
				fromAgents++
			} else {
				fromBrowser++
			}
		}
		if most := actionBurst + int(30*time.Second/actionEvery) + 1; fromAgents > most || fromAgents < most-3 || fromBrowser != messageBurst/2-5 {
			t.Errorf("%d orders of two agents and %d of the browser are in the log, want at most %d", fromAgents, fromBrowser, most)
		}
		if refused[0] < 100 || refused[1] < 100 {
			t.Errorf("the agents were refused %v times, so this is no flood", refused)
		}
	})
}

// What one seat or player uses up is there for all others.
func TestBudgetsAreForOneSeat(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	kinds := []Budget{BudgetReads, BudgetActions, BudgetChat, BudgetDryRuns}
	for _, what := range kinds {
		wait.UseUp(t, "the budget for "+string(what), func() bool { return l.Agent(matchID, 1, what) == nil })
	}
	wait.UseUp(t, "one of the budgets of alice", func() bool {
		return l.AgentCall("alice-id") == 0 && l.AgentRead("alice") == 0 && l.ReadLog("alice") == 0
	})
	wait.UseUp(t, "the budget for calls", func() bool { return l.AgentCall("alice-id") == 0 })
	for _, key := range []seatKey{{matchID, 2}, {"match-2", 1}} {
		for _, what := range kinds {
			if err := l.Agent(key.match, key.seat, what); err != nil {
				t.Errorf("%v pays for alice: %v", key, err)
			}
		}
	}
	if l.AgentCall("bob-id") != 0 || l.AgentRead("bob") != 0 || l.ReadLog("bob") != 0 || l.ticket("alice") != 0 {
		t.Error("somebody else pays for alice")
	}
	if got := l.AgentCall("alice-id"); got != callEvery {
		t.Errorf("alice waits %v for a call", got)
	}
	pass(callEvery)
	if l.AgentCall("alice-id") != 0 {
		t.Error("alice waits too long")
	}
	pass(time.Hour)
	l.AgentCall("carol-id")
	if len(l.seats) != 0 || len(l.users) != 0 || len(l.callers) != 1 {
		t.Errorf("%d seats, %d players and %d callers are not forgotten", len(l.seats), len(l.users), len(l.callers))
	}
}

func TestAgentsLeft(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	want := func(when string, all ...Left) {
		t.Helper()
		if got := l.AgentsLeft(matchID, 1); !slices.Equal(got, all) {
			t.Errorf("%s: %+v, want %+v", when, got, all)
		}
	}
	reads, actions, chat := Left{BudgetReads, readBurst, readBurst, 0}, Left{BudgetActions, actionBurst, actionBurst, 0}, Left{BudgetChat, 3, 3, 0}
	want("a new seat", reads, actions, chat)
	if len(l.seats) != 0 {
		t.Error("looking makes a seat")
	}
	for range 3 {
		_ = l.Agent(matchID, 1, BudgetReads)
	}
	_ = l.Agent(matchID, 1, BudgetChat)
	reads.Left, reads.Full = readBurst-3, 3*readEvery
	actions.Left, actions.Full = actionBurst-1, actionEvery
	chat.Left, chat.Full = 2, chatEvery
	want("three reads and a message", reads, actions, chat)
	pass(time.Minute)
	// The browser uses the tokens too.
	spendMessages(t, l, messageBurst/2, Allowed)
	want("a busy browser", Left{BudgetReads, readBurst, readBurst, 0}, Left{BudgetActions, 0, actionBurst, actionBurst * messageEvery}, Left{BudgetChat, 0, 3, 3 * messageEvery})
}

// The agent gets a time to wait also if the match itself has too many commands of the seat.
func TestAFullMatchSaysWhenToTryAgain(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		var answers []<-chan agentAnswer
		for n := range kernel.MaxWaiting + 1 {
			s.rest()
			answers = append(answers, s.orderSoon(train(1+n, s.province(1))))
			synctest.Wait()
		}
		refused := 0
		for _, answer := range answers {
			if got := wait.Receive(s.t, time.Minute, "the answer to an order", answer); got.err != nil {
				refused++
				s.wantSpent("one too many", got.err, BudgetActions, time.Second)
			} else if got.result.GetCode() != codeAccepted {
				s.t.Errorf("%v", got.result)
			}
		}
		if refused != 1 {
			s.t.Errorf("%d are refused", refused)
		}
	})
}
