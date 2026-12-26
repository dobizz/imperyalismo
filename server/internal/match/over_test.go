package match

import (
	"errors"
	"testing"
	"testing/synctest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// startPlot is startServer with nations that lose.
func startPlot(t *testing.T, s *memory, p plot) *server {
	t.Helper()
	return startServer(t, s, func(c *HostConfig) { c.Rules = p.rules(t) })
}

func (e *eye) wantOver(t *testing.T, want *pb.GameOver) {
	t.Helper()
	if len(e.over) != 1 || !proto.Equal(e.over[0], want) {
		t.Errorf("told %v, want %v", e.over, want)
	}
}

func (s *memory) wantSeat(t *testing.T, no int, route string, tick int64) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if seat := s.match.Seats[no-1]; seat.Elimination != route || seat.EliminatedTick != tick {
		t.Errorf("stored seat %+v, want %q at %d", seat, route, tick)
	}
}

// A nation that has lost sees nothing more, and the match goes on without it, also after a restart.
func TestLoserIsDismissed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, p := newMemory(), plot{second: 5}
		v := startPlot(t, s, p)
		var stays, loses, late eye
		m := v.running(t)
		for seat, e := range map[kernel.Seat]*eye{1: &stays, 2: &loses} {
			if _, err := m.Attach(t.Context(), seat, e); err != nil {
				t.Fatal(err)
			}
		}
		v.ticks(3)
		if _, err := m.Submit(t.Context(), 2, store.SourceBot, kernel.CommandID{7}, []byte("ok")); err != nil {
			t.Fatal(err)
		}
		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "losers" {
					return errDatabase
				}
				return nil
			}
		})
		v.ticks(5)
		told := &pb.GameOver{Route: pb.EliminationRoute_ELIMINATION_ROUTE_RESIGNED, Tick: 5}
		loses.wantOver(t, told)
		if loses.views != 5 || len(loses.ran) != 1 || stays.views != 9 || len(stays.over) != 0 {
			t.Errorf("the loser saw %+v, the other %+v", loses, stays)
		}
		if seats := m.Seats(); seats[1].Elimination != store.EliminationResigned || seats[1].EliminatedTick != 5 || seats[0].Elimination != "" {
			t.Errorf("seats %+v", seats)
		}
		v.wantLog(t, "eliminations not saved")
		s.wantSeat(t, 2, "", 0)
		if _, err := m.Attach(t.Context(), 2, &late); !errors.Is(err, ErrGameOver) || late.views != 0 {
			t.Errorf("Attach() = %v with %d views", err, late.views)
		}
		late.wantOver(t, told)

		// The next renewal tries again.
		s.set(func() { s.fail = nil })
		v.ticks(int(leaseTime / renewalsPerLease / TickLength))
		s.wantSeat(t, 2, store.EliminationResigned, 5)
		if seats := m.Seats(); seats[1].Elimination != store.EliminationResigned {
			t.Error("the new seats have forgotten it")
		}
		v.stop()

		// Even if the database has never heard of it, a restart brings it back.
		s.set(func() { s.match.Seats[1].Elimination, s.match.Seats[1].EliminatedTick = "", 0 })
		v = startPlot(t, s, p)
		if seats := v.running(t).Seats(); seats[1].Elimination != store.EliminationResigned {
			t.Errorf("seats after a restart %+v", seats)
		}
		s.wantSeat(t, 2, store.EliminationResigned, 5)
		var again eye
		if _, err := v.running(t).Attach(t.Context(), 2, &again); !errors.Is(err, ErrGameOver) {
			t.Errorf("Attach() after a restart = %v", err)
		}
		again.wantOver(t, told)
		v.stop()
	})
}

// A match that is over tells everybody, saves its end and does not run any more.
func TestMatchEnds(t *testing.T) {
	for name, tt := range map[string]struct {
		plot   plot
		winner int
		first  *pb.GameOver
		second *pb.GameOver
	}{
		"won": {
			plot{second: 5, wins: true},
			1,
			&pb.GameOver{Tick: 5, MatchOver: true, Won: true, Winner: "nation_a"},
			&pb.GameOver{Tick: 5, MatchOver: true, Winner: "nation_a", Route: pb.EliminationRoute_ELIMINATION_ROUTE_RESIGNED},
		},
		"nobody is left": {
			plot{second: 5, first: 5},
			0,
			&pb.GameOver{Tick: 5, MatchOver: true, Route: pb.EliminationRoute_ELIMINATION_ROUTE_MILITARY},
			&pb.GameOver{Tick: 5, MatchOver: true, Route: pb.EliminationRoute_ELIMINATION_ROUTE_RESIGNED},
		},
	} {
		for _, fails := range []string{"", "losers", "finish"} {
			t.Run(name+" "+fails, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					s := newMemory()
					v := startPlot(t, s, tt.plot)
					m := v.running(t)
					var first, second eye
					for seat, e := range map[kernel.Seat]*eye{1: &first, 2: &second} {
						if _, err := m.Attach(t.Context(), seat, e); err != nil {
							t.Fatal(err)
						}
					}
					s.set(func() {
						s.fail = func(operation string) error {
							if operation == fails {
								return errDatabase
							}
							return nil
						}
					})
					v.clock.advance(TickLength * 4)
					v.clock.advance(TickLength * 4) // Caught up in one go, but not beyond the end.
					synctest.Wait()
					first.wantOver(t, tt.first)
					second.wantOver(t, tt.second)
					if m.Tick() != 5 || m.Err() != nil {
						t.Errorf("ended at tick %d with %v", m.Tick(), m.Err())
					}
					if fails != "" {
						if s.match.Status != store.StatusRunning {
							t.Errorf("status %s", s.match.Status)
						}
						s.set(func() { s.fail = nil })
						v.clock.advance(scanEvery) // It is recovered, and ends again.
						synctest.Wait()
					}
					if s.match.Status != store.StatusFinished || s.match.WinnerSeat != tt.winner || s.newest() != 5 {
						t.Errorf("stored %+v, snapshot at %d", s.match.Match, s.newest())
					}
					s.wantSeat(t, 2, store.EliminationResigned, 5)
					if _, ok := v.Match(matchID); ok {
						t.Error("it still runs")
					}
					v.ticks(20)
					if len(v.Matches()) != 0 {
						t.Error("it runs again")
					}
					v.stop()
				})
			})
		}
	}
}

// Commands that came too late to run do not carry a match beyond its end.
func TestReplayStopsAtTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := crash(t) // The last command is at tick 92.
		s.match.CurrentTick = 97
		v := startPlot(t, s, plot{second: 90, wins: true})
		if s.match.Status != store.StatusFinished || s.match.CurrentTick != 90 || s.newest() != 90 {
			t.Errorf("finished at tick %d, snapshot at %d\n%s", s.match.CurrentTick, s.newest(), &v.logs)
		}
		v.stop()
	})
}
