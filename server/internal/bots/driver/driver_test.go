package driver

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

var loadContent = sync.OnceValues(func() (*content.Set, error) {
	return content.Load(os.DirFS("../../../../content"))
})

// table is a match as a test sees it: the real one, with seats that the test changes, a log in memory and
// a note of every tick that did not come on time.
type table struct {
	*match.Match
	config state.Config
	game   *state.Match
	seats  atomic.Pointer[[]store.Seat]
	// submit is used instead of the match if it is set.
	submit func(ctx context.Context, seat kernel.Seat, source store.Source, id kernel.CommandID, payload []byte) (kernel.Receipt, error)

	mu       sync.Mutex
	commands []store.Command
	nations  []string // By seat, from 1.
	late     []kernel.Tick
}

func (b *table) Seats() []store.Seat { return *b.seats.Load() }

func (b *table) Submit(
	ctx context.Context, seat kernel.Seat, source store.Source, id kernel.CommandID, payload []byte,
) (kernel.Receipt, error) {
	if b.submit != nil {
		return b.submit(ctx, seat, source, id, payload)
	}
	return b.Match.Submit(ctx, seat, source, id, payload)
}

func (b *table) SaveCommands(_ context.Context, commands []store.Command) ([]int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var saved []int64
	for _, c := range commands {
		b.commands = append(b.commands, c)
		saved = append(saved, c.Sequence)
	}
	return saved, nil
}

func (b *table) log() []store.Command {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.commands)
}

// sit gives seats to bots of one level, and the others to people.
func (b *table) sit(level string, botSeats ...int) {
	var seats []store.Seat
	for no := 1; no <= len(b.config.Seats); no++ {
		seat := store.Seat{No: no, Controller: store.ControllerHuman, User: "someone"}
		if slices.Contains(botSeats, no) {
			seat = store.Seat{No: no, Controller: store.ControllerBot, BotLevel: level}
		}
		seats = append(seats, seat)
	}
	b.seats.Store(&seats)
}

// awayAfter is after how many ticks a caretaker comes at a table: two minutes, so that the tests do not take long.
const awayAfter = 600

// newTable starts a match of two seats that are people's. Call it inside a synctest bubble.
func newTable(t *testing.T) *table {
	t.Helper()
	set, err := loadContent()
	if err != nil {
		t.Fatal(err)
	}
	b := &table{}
	for key := range set.Playable() {
		if b.nations = append(b.nations, key); len(b.nations) == 2 {
			break
		}
	}
	b.config = state.Config{Content: set, Seed: []byte("a seed of 16 byt"), Seats: map[kernel.Seat]string{}, Days: 7}
	for i, key := range b.nations {
		b.config.Seats[kernel.Seat(i+1)] = key //nolint:gosec // Two seats.
	}
	if b.game, err = state.New(b.config); err != nil {
		t.Fatal(err)
	}
	b.sit("insane")
	start := time.Now()
	b.Match, err = match.Start(context.Background(), match.Config{
		Simulation: b.game, Commands: b.game, Log: b, Feed: b.game.Feed,
		Over:           func(seat kernel.Seat) *pb.GameOver { return match.GameOver(b.game, seat) },
		Ended:          func() bool { _, over := b.game.Over(); return over },
		CaretakerAfter: awayAfter,
		LastVisit: func(seat kernel.Seat) (kernel.Tick, bool) {
			return 0, b.Seats()[seat-1].Controller == store.ControllerHuman
		},
		OnTick: func(tick kernel.Tick, _ []kernel.Outcome) error {
			if time.Since(start) != time.Duration(tick)*match.TickLength {
				b.late = append(b.late, tick)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// server is a driver for one table.
type server struct {
	t       *testing.T
	driver  *Driver
	metrics *telemetry.Metrics
	logs    *logs
	cancel  context.CancelFunc
	done    chan struct{}
}

type logs struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func serve(t *testing.T, b *table, change func(*Config)) *server {
	t.Helper()
	metrics, output := telemetry.NewMetrics(), &logs{}
	config := Config{
		Matches: func() map[store.MatchID]Match { return map[store.MatchID]Match{"m1": b} },
		Content: b.config.Content, Limits: gateway.NewLimits(nil), Metrics: metrics.Bots(),
		Logger: slog.New(slog.NewTextHandler(output, nil)),
	}
	if change != nil {
		change(&config)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &server{t: t, driver: New(config), metrics: metrics, logs: output, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		s.driver.Run(ctx)
	}()
	return s
}

func (s *server) stop() {
	s.cancel()
	wait.Receive(s.t, time.Minute, "the driver to stop", s.done) // On the clock of the bubble, which its timers would move for ever.
}

// want checks metrics.
func (s *server) want(t *testing.T, values map[string]int) {
	t.Helper()
	w := httptest.NewRecorder()
	s.metrics.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for name, value := range values {
		if !strings.Contains(w.Body.String(), "\n"+name+" "+strconv.Itoa(value)+"\n") {
			i := strings.Index(w.Body.String(), "\n"+name+" ")
			line := ""
			if i >= 0 {
				line, _, _ = strings.Cut(w.Body.String()[i+1:], "\n")
			}
			t.Errorf("want %s %d, got %q", name, value, line)
		}
	}
}

// close ends the match and checks that every tick came on time.
func (b *table) close(t *testing.T) {
	t.Helper()
	if err := b.Stop(); err != nil {
		t.Error(err)
	}
	if len(b.late) > 0 {
		t.Errorf("ticks %v came late", b.late)
	}
}

// run lets the time of a match pass.
func run(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func embargo(nation string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SetEmbargo{SetEmbargo: &pb.SetEmbargo{Nation: nation, Closed: true}}}
}

func TestASlowBotDoesNotDelayATick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1, 2)
		var calls atomic.Int32
		s := serve(t, b, func(c *Config) {
			c.Thinkers = 2
			c.Brain = brain(func(context.Context, bots.Turn) []*pb.Command {
				calls.Add(1)
				time.Sleep(10 * time.Minute) // Whatever the deadline says.
				return []*pb.Command{embargo(b.nations[0])}
			})
		})
		run(time.Minute)
		if tick := b.Tick(); tick != 300 {
			t.Errorf("tick %d after a minute", tick)
		}
		// Each bot thinks once and is not asked again while it does.
		if n := calls.Load(); n != 2 {
			t.Errorf("%d calls", n)
		}
		s.want(t, map[string]int{"bots_running": 2, "bot_decisions_total": 2, "bot_late_decisions_total": 2})
		stopped := time.Now()
		s.stop() // It does not wait for the brains.
		if time.Since(stopped) != 0 {
			t.Errorf("stopping took %v", time.Since(stopped))
		}
		s.want(t, map[string]int{"bots_running": 0})
		b.close(t)
		if len(b.log()) != 0 {
			t.Errorf("late commands were given: %v", b.log())
		}
		time.Sleep(10 * time.Minute) // The brains return.
		s.want(t, map[string]int{"bot_decision_seconds_count": 2})
	})
}

func TestBotCommandsAreLoggedAndReplayed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 2)
		var turns []bots.Turn
		s := serve(t, b, func(c *Config) {
			c.Brain = brain(func(_ context.Context, turn bots.Turn) []*pb.Command {
				if turns = append(turns, turn); len(turns) == 1 {
					return []*pb.Command{embargo(b.nations[0]), embargo("nowhere")}
				}
				return nil
			})
		})
		run(10 * time.Second)
		s.stop()
		end := b.Tick()
		b.close(t)

		log := b.log()
		if len(log) != 2 || log[0].Source != store.SourceBot || log[0].Seat != 2 {
			t.Fatalf("log = %+v", log)
		}
		if len(turns) < 3 || turns[1].View.GetTick() <= turns[0].View.GetTick() ||
			turns[0].View.GetNation() != b.nations[1] || len(turns[2].Results) != 0 {
			t.Fatalf("%d turns", len(turns))
		}
		results := turns[1].Results
		if len(results) != 2 || results[0].Result.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED ||
			results[1].Result.GetCode() == results[0].Result.GetCode() ||
			results[0].Command.GetSetEmbargo().GetNation() != b.nations[0] ||
			results[0].Result.GetTick() != uint32(log[0].Tick) { //nolint:gosec // Small.
			t.Errorf("results = %v", results)
		}
		s.want(t, map[string]int{"bot_refused_commands_total": 1})

		replay, err := state.New(b.config)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range log {
			if err := replay.Enqueue(kernel.Command{
				Tick: kernel.Tick(c.Tick), Sequence: kernel.Sequence(c.Sequence), Seat: kernel.Seat(c.Seat), //nolint:gosec // Seat 2.
				ID: kernel.CommandID(c.ID), Payload: c.Payload,
			}); err != nil {
				t.Fatal(err)
			}
		}
		for replay.Tick() < end {
			if err := replay.Step(); err != nil {
				t.Fatal(err)
			}
		}
		want, err := b.game.Hash()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := replay.Hash(); err != nil || got != want {
			t.Errorf("the replay gives another state, %v", err)
		}
	})
}

func TestBotsDecideByTicks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("easy", 2)
		var ticks []uint32
		s := serve(t, b, func(c *Config) {
			c.Brain = brain(func(_ context.Context, turn bots.Turn) []*pb.Command {
				ticks = append(ticks, turn.View.GetTick())
				return nil
			})
		})
		run(150 * time.Second)
		if err := b.Pause(t.Context()); err != nil {
			t.Fatal(err)
		}
		run(time.Hour) // A paused match has no decisions.
		if err := b.Resume(t.Context()); err != nil {
			t.Fatal(err)
		}
		run(time.Minute)
		if want := []uint32{18, 318, 618, 918}; !slices.Equal(ticks, want) {
			t.Errorf("decided at %v, want %v", ticks, want)
		}
		s.stop()
		_ = b.Stop() // The ticks are not on time after a pause.
	})
}

func TestBotsFollowTheSeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		var games []bots.Game
		var turns atomic.Int32
		s := serve(t, b, func(c *Config) {
			c.Brain = func(g bots.Game) bots.Brain {
				games = append(games, g)
				return think(func(context.Context, bots.Turn) []*pb.Command { turns.Add(1); return nil })
			}
		})
		run(5 * time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		b.sit("insane", 1)
		run(5 * time.Second)
		s.want(t, map[string]int{"bots_running": 1})
		b.sit("hard", 1) // Another level is another bot.
		run(10 * time.Second)
		s.want(t, map[string]int{"bots_running": 1})
		b.sit("hard") // A person again.
		run(2 * time.Second)
		before := turns.Load()
		run(10 * time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		if turns.Load() != before || len(games) != 2 || games[0].Level != "insane" || games[1].Level != "hard" ||
			games[0].Seed == games[1].Seed {
			t.Errorf("%d turns after %d, games %+v", turns.Load(), before, games)
		}
		b.sit("hard", 1, 2)
		run(2 * time.Second)
		s.want(t, map[string]int{"bots_running": 2})
		b.close(t) // The bots end with their match.
		synctest.Wait()
		s.want(t, map[string]int{"bots_running": 0})
		run(3 * time.Second) // It is not started again, although it is still listed.
		s.stop()
		if got := s.logs.String(); got != "" {
			t.Errorf("logs: %s", got)
		}
	})
}

func TestASeatThatPassedToAPersonGetsNoCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1)
		s := serve(t, b, func(c *Config) {
			c.Brain = brain(func(context.Context, bots.Turn) []*pb.Command {
				b.sit("insane")
				return []*pb.Command{embargo(b.nations[1])}
			})
		})
		run(10 * time.Second)
		s.stop()
		b.close(t)
		if len(b.log()) != 0 {
			t.Errorf("log = %+v", b.log())
		}
		s.want(t, map[string]int{"bot_decisions_total": 1, "bots_running": 0})
	})
}

// A person takes the seat in the middle of a turn and leaves before the driver looks again.
func TestASeatThatComesBackAtOnceGetsANewBot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1)
		var brains, turns atomic.Int32
		s := serve(t, b, func(c *Config) {
			c.Brain = func(bots.Game) bots.Brain {
				brains.Add(1)
				return think(func(context.Context, bots.Turn) []*pb.Command {
					if turns.Add(1) == 1 {
						b.sit("insane")
						time.AfterFunc(match.TickLength/10, func() { b.sit("insane", 1) })
					}
					return []*pb.Command{embargo(b.nations[1])}
				})
			}
		})
		run(10 * time.Second)
		s.want(t, map[string]int{"bots_running": 1})
		if brains.Load() != 2 || turns.Load() < 5 {
			t.Errorf("%d brains had %d turns", brains.Load(), turns.Load())
		}
		s.stop()
		b.close(t)
	})
}

func TestAFloodingBotHasTheLimitsOfAPlayer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1)
		var results []bots.Result
		s := serve(t, b, func(c *Config) {
			c.Brain = brain(func(_ context.Context, turn bots.Turn) []*pb.Command {
				results = append(results, turn.Results...)
				answer := make([]*pb.Command, 500)
				for i := range answer {
					answer[i] = embargo(b.nations[1])
				}
				return answer
			})
		})
		run(20 * time.Second)
		s.stop()
		b.close(t)
		// The bucket holds 100 and gains 20 a second, like that of a player.
		if n := len(b.log()); n < 100 || n > 100+20*20 {
			t.Errorf("%d commands in the log", n)
		}
		limited := slices.ContainsFunc(results, func(r bots.Result) bool {
			return r.Result.GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED
		})
		if !limited {
			t.Error("no command was rate limited")
		}
	})
}

func TestACrashedBotStartsAfreshAtItsNextTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("hard", 1)
		var started []time.Time
		s := serve(t, b, func(c *Config) {
			c.Brain = func(bots.Game) bots.Brain {
				started = append(started, time.Now())
				return think(func(context.Context, bots.Turn) []*pb.Command { panic("the secret plan") })
			}
		})
		run(time.Minute)
		s.stop()
		b.close(t)
		if len(started) < 10 || started[1].Sub(started[0]) != 5*time.Second {
			t.Errorf("%d brains, started at %v", len(started), started)
		}
		s.want(t, map[string]int{"bot_panics_total": len(started)})
		if got := s.logs.String(); !strings.Contains(got, "match=m1 seat=1") || strings.Contains(got, "secret") {
			t.Errorf("logs: %s", got)
		}
	})
}

func TestAnAnswerAfterTheDeadlineIsThrownAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("medium", 1)
		var budget time.Duration
		s := serve(t, b, func(c *Config) {
			c.Brain = brain(func(ctx context.Context, _ bots.Turn) []*pb.Command {
				deadline, _ := ctx.Deadline()
				budget = time.Until(deadline)
				<-ctx.Done()
				return []*pb.Command{embargo(b.nations[1])}
			})
		})
		run(50 * time.Second)
		s.stop()
		b.close(t)
		if budget != thinkTime || len(b.log()) != 0 {
			t.Errorf("budget %v, log %v", budget, b.log())
		}
		s.want(t, map[string]int{"bot_decisions_total": 2, "bot_late_decisions_total": 2})
	})
}

func TestOnlySoManyBrainsThinkAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1, 2)
		var now, most, calls atomic.Int32
		s := serve(t, b, func(c *Config) {
			c.Thinkers = 1
			c.Brain = brain(func(context.Context, bots.Turn) []*pb.Command {
				most.Store(max(most.Load(), now.Add(1)))
				calls.Add(1)
				time.Sleep(900 * time.Millisecond)
				now.Add(-1)
				return nil
			})
		})
		run(20 * time.Second)
		if most.Load() != 1 || calls.Load() < 15 {
			t.Errorf("%d at once, %d calls", most.Load(), calls.Load())
		}
		b.close(t) // One bot waits for a place to think, and stops with the match.
		synctest.Wait()
		s.stop()
		time.Sleep(time.Second) // The last brain returns.
		if New(Config{}).config.Thinkers < 1 {
			t.Error("no brain may think")
		}
	})
}

func TestStoppingWhileBrainsThinkOrWait(t *testing.T) {
	for name, end := range map[string]func(*table, *server){
		"server": func(_ *table, s *server) { s.stop() },
		"match":  func(b *table, _ *server) { _ = b.Stop() },
		"late, then server": func(_ *table, s *server) {
			time.Sleep(2 * thinkTime)
			s.stop()
		},
		"late, then match": func(b *table, _ *server) {
			time.Sleep(2 * thinkTime)
			_ = b.Stop()
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newTable(t)
				b.sit("insane", 1, 2)
				s := serve(t, b, func(c *Config) {
					c.Thinkers = 1
					c.Brain = brain(func(context.Context, bots.Turn) []*pb.Command {
						time.Sleep(time.Minute)
						return nil
					})
				})
				run(2500 * time.Millisecond)
				end(b, s)
				synctest.Wait()
				s.want(t, map[string]int{"bot_decisions_total": 1})
				s.stop()
				_ = b.Stop()
				time.Sleep(3 * time.Minute)
			})
		})
	}
}

func TestWhatTheMatchAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1)
		var sent []time.Time
		b.submit = func(context.Context, kernel.Seat, store.Source, kernel.CommandID, []byte) (kernel.Receipt, error) {
			switch sent = append(sent, time.Now()); len(sent) {
			case 1:
				return kernel.Receipt{}, match.ErrRefused
			case 2:
				return kernel.Receipt{}, errors.New("something else")
			case 3:
				return kernel.Receipt{Result: kernel.NotAble}, nil
			case 4: // Stored late, so the one after it has to wait.
				return kernel.Receipt{Tick: b.Tick() + 10}, nil
			case 5:
				return kernel.Receipt{}, nil
			}
			return kernel.Receipt{}, match.ErrStopped
		}
		var results []bots.Result
		s := serve(t, b, func(c *Config) {
			c.Brain = brain(func(_ context.Context, turn bots.Turn) []*pb.Command {
				results = append(results, turn.Results...)
				if len(sent) == 0 {
					return []*pb.Command{embargo("a"), embargo("b"), embargo("c")}
				}
				return []*pb.Command{embargo("d"), embargo("e"), embargo("f")}
			})
		})
		run(20 * time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		s.stop()
		b.close(t)
		if len(sent) != 6 || sent[4].Sub(sent[3]) < 7*match.TickLength {
			t.Errorf("sent at %v", sent)
		}
		codes := []pb.CommandResultCode{}
		for _, r := range results {
			codes = append(codes, r.Result.GetCode())
		}
		want := []pb.CommandResultCode{pb.CommandResultCode(kernel.Malformed), pb.CommandResultCode(kernel.NotAble)}
		if !slices.Equal(codes, want) || !strings.Contains(s.logs.String(), "something else") {
			t.Errorf("results %v, logs %s", codes, s.logs)
		}
	})
}

func TestStoppingWhileACommandWaitsForItsTurn(t *testing.T) {
	for name, end := range map[string]func(*table, *server){
		"server": func(_ *table, s *server) { s.stop() },
		"match":  func(b *table, _ *server) { _ = b.Stop() },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newTable(t)
				b.sit("insane", 1)
				var sent atomic.Int32
				b.submit = func(context.Context, kernel.Seat, store.Source, kernel.CommandID, []byte) (kernel.Receipt, error) {
					sent.Add(1)
					return kernel.Receipt{Tick: 1 << 30}, nil
				}
				s := serve(t, b, func(c *Config) {
					c.Brain = brain(func(context.Context, bots.Turn) []*pb.Command {
						return []*pb.Command{embargo("a"), embargo("b")}
					})
				})
				run(5 * time.Second)
				end(b, s)
				synctest.Wait()
				s.want(t, map[string]int{"bots_running": 0})
				s.stop()
				_ = b.Stop()
				if sent.Load() != 1 {
					t.Errorf("%d commands", sent.Load())
				}
			})
		})
	}
}

func TestASeatWithoutANationHasNoBot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.seats.Store(&[]store.Seat{{No: 9, Controller: store.ControllerBot, BotLevel: "easy"}})
		s := serve(t, b, nil)
		run(3 * time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		if got := s.logs.String(); strings.Count(got, "bot does not start") != 1 {
			t.Errorf("logs: %s", got)
		}
		b.seats.Store(&[]store.Seat{{No: 9, Controller: store.ControllerHuman}, {No: 1, Controller: store.ControllerBot}})
		run(30 * time.Second) // With the brain that does nothing.
		s.want(t, map[string]int{"bots_running": 1, "bot_decisions_total": 1})
		b.close(t)
		synctest.Wait()
		s.stop()
	})
}

// A bot whose nation has lost stops, and is not started again, whether the driver learns it from the match or the seats.
func TestABotThatHasLostStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newTable(t)
		b.sit("insane", 1, 2)
		turns := 0
		s := serve(t, b, func(c *Config) {
			c.Brain = func(g bots.Game) bots.Brain {
				return think(func(context.Context, bots.Turn) []*pb.Command {
					if g.Nation != b.nations[0] {
						return nil
					}
					turns++
					return []*pb.Command{{Intention: &pb.Command_Resign{Resign: &pb.Resign{}}}}
				})
			}
		})
		run(20 * time.Second)
		s.want(t, map[string]int{"bots_running": 0}) // The other one has won, which ends the match.
		if fall, lost := b.game.Fall(1); !lost || turns != 1 {
			t.Errorf("%+v, %t after %d turns", fall, lost, turns)
		}
		s.stop()
		b.close(t)

		b = newTable(t)
		b.seats.Store(&[]store.Seat{{No: 1, Controller: store.ControllerBot, BotLevel: "easy", Elimination: store.EliminationMilitary}})
		s = serve(t, b, nil)
		run(3 * time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		b.close(t)
		s.stop()
		if got := s.logs.String(); got != "" {
			t.Errorf("logs: %s", got)
		}
	})
}

func TestIDs(t *testing.T) {
	a, b := newID(), newID()
	if a == b || a[6]>>4 != 4 || a[8]>>6 != 2 {
		t.Errorf("newID() = %x, %x", a, b)
	}
}
