package driver

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func treaty(nation string, number uint32, terms ...*pb.TreatyTerm) *pb.Treaty {
	x := &pb.Treaty{Nation: nation, Number: number}
	for _, term := range terms {
		x.Clauses = append(x.Clauses, &pb.TreatyClause{Term: term})
	}
	return x
}

func pays(payer pb.TreatySide) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Payment{Payment: &pb.TreatyPayment{Payer: payer, Asset: &pb.TreatyPayment_Money{Money: 1000}}}}
}

// Every kind of command must be in one of the two lists here, so a new one makes the test fail until somebody decides.
func TestWhatACaretakerMayDo(t *testing.T) {
	peace := &pb.TreatyTerm{Term: &pb.TreatyTerm_Peace{Peace: &pb.TreatyPeace{}}}
	calm := &pb.TreatyTerm{Term: &pb.TreatyTerm_NonAggressionPact{NonAggressionPact: &pb.TreatyNonAggressionPact{Hours: 24}}}
	alliance := &pb.TreatyTerm{Term: &pb.TreatyTerm_Alliance{Alliance: &pb.TreatyAlliance{Hours: 24}}}
	defence := &pb.TreatyTerm{Term: &pb.TreatyTerm_DefensivePact{DefensivePact: &pb.TreatyDefensivePact{Hours: 24}}}
	vassal := &pb.TreatyTerm{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: pb.TreatySide_TREATY_SIDE_SENDER}}}
	gift, tribute := pays(pb.TreatySide_TREATY_SIDE_OTHER), pays(pb.TreatySide_TREATY_SIDE_SENDER)
	own, signed := treaty("b", 9, peace), treaty("b", 10, peace)
	own.Proposed, signed.Signed = true, true
	view := &pb.ViewSnapshot{
		Economy: &pb.Economy{Finances: &pb.Finances{Debt: 1}},
		Treaties: &pb.Treaties{Treaties: []*pb.Treaty{
			treaty("b", 1, peace), treaty("b", 2, calm, gift), treaty("b", 3, peace, tribute), treaty("b", 4, alliance), treaty("b", 5, defence),
			treaty("b", 6, peace, vassal), treaty("b", 7), treaty("b", 8, pays(pb.TreatySide_TREATY_SIDE_UNSPECIFIED)), own, signed,
		}},
	}
	sign := func(nation string, number uint32) *pb.Command {
		return &pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: nation, Number: number}}}
	}
	propose := func(terms ...*pb.TreatyTerm) *pb.Command {
		return &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: "b", Terms: terms}}}
	}
	conference := func(accept bool) *pb.Command {
		return &pb.Command{Intention: &pb.Command_AnswerConference{AnswerConference: &pb.AnswerConference{Accept: accept}}}
	}
	post := func(price int64, partners ...string) *pb.Command {
		return &pb.Command{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{Price: price, Partners: partners}}}
	}
	train := func(artisans, masters uint32) *pb.Command {
		return &pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Artisans: artisans, Masters: masters}}}
	}
	subsidy := func(ducats uint32) *pb.Command {
		return &pb.Command{Intention: &pb.Command_SubsidizeMinorNation{SubsidizeMinorNation: &pb.SubsidizeMinorNation{Ducats: ducats}}}
	}
	// By the content of the command.
	some := map[string]struct{ may, mayNot []*pb.Command }{
		"accept_treaty": {
			[]*pb.Command{sign("b", 1), sign("b", 2)},
			[]*pb.Command{
				sign("b", 3), sign("b", 4), sign("b", 5), sign("b", 6), sign("b", 7), sign("b", 8), sign("b", 9), sign("b", 10), sign("b", 11),
				sign("c", 1),
			},
		},
		"propose_treaty": {
			[]*pb.Command{propose(peace)},
			[]*pb.Command{propose(), propose(peace, tribute), propose(calm), propose(alliance), propose(vassal)},
		},
		"answer_conference":      {[]*pb.Command{conference(false)}, []*pb.Command{conference(true)}},
		"post_offer":             {[]*pb.Command{post(1)}, []*pb.Command{post(0), post(1, "b")}},
		"train_workers":          {[]*pb.Command{train(0, 0)}, []*pb.Command{train(1, 0), train(0, 1)}},
		"subsidize_minor_nation": {[]*pb.Command{subsidy(0)}, []*pb.Command{subsidy(5)}},
	}
	always := strings.Fields(`queue_building move_construction cancel_construction cancel_prospecting cancel_offer recruit_unit
		cancel_recruitment disband_unit move_units`)
	never := strings.Fields(`counter_treaty close_treaty_proposal break_treaty declare_war open_conference set_demands choose_event
		prospect_province set_tariff set_embargo move_recruitment stop_units attack_unit patrol_units guard_units set_stance
		queue_research move_research cancel_research recruit_spy send_spy recall_spy dismiss_spy embark_units disembark_ships
		set_reserve put_rule move_rule remove_rule answer_call release_vassal resign propose_resolution withdraw_resolution cast_vote
		move_capital cancel_capital_move`)

	decided := map[string]bool{}
	check := func(name string, c *pb.Command, want bool) {
		t.Helper()
		decided[name] = true
		if got := caretakerMay(view, c); got != want {
			t.Errorf("%v: %v, want %v", c, got, want)
		}
	}
	for name, c := range some {
		for _, x := range c.may {
			check(name, x, true)
		}
		for _, x := range c.mayNot {
			check(name, x, false)
		}
	}
	fields := (&pb.Command{}).ProtoReflect().Descriptor().Oneofs().ByName("intention").Fields()
	empty := func(name string) *pb.Command {
		c := &pb.Command{}
		field := fields.ByName(protoreflect.Name(name))
		if field == nil {
			t.Fatalf("no command %s", name)
		}
		c.ProtoReflect().Set(field, c.ProtoReflect().NewField(field))
		return c
	}
	for _, name := range always {
		check(name, empty(name), true)
	}
	for _, name := range never {
		check(name, empty(name), false)
	}
	for i := range fields.Len() {
		if name := string(fields.Get(i).Name()); !decided[name] {
			t.Errorf("nobody has decided whether a caretaker may give %s", name)
		}
	}
	if caretakerMay(view, &pb.Command{}) || caretakerMay(nil, sign("b", 1)) {
		t.Error("it may do what nobody knows")
	}
	view.Economy.Finances.Debt = 0
	if caretakerMay(view, empty("disband_unit")) {
		t.Error("it may disband the army of a nation without debts")
	}
}

func declare(nation string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: nation}}}
}

func farm() *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelConstruction{CancelConstruction: &pb.CancelConstruction{Province: "nowhere", Construction: 1}}}
}

func TestACaretakerComesAndLeavesAtOnce(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		b := newTable(t)
		var games []bots.Game
		var refused atomic.Int32
		var slow, deciding atomic.Bool
		s := serve(t, b, func(c *Config) {
			c.Brain = func(bots.Game) bots.Brain { t.Error("the seat got the bot of a level"); return bots.Idle(bots.Game{}) }
			c.Caretaker = func(g bots.Game) bots.Brain {
				games = append(games, g)
				return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
					for _, r := range turn.Results {
						if r.Command.GetDeclareWar() != nil && r.Result.GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE {
							refused.Add(1)
						}
					}
					if slow.Load() {
						deciding.Store(true)
						<-ctx.Done()
						deciding.Store(false)
					}
					return []*pb.Command{declare(b.nations[1]), farm()}
				})
			}
		})
		run(awayAfter*match.TickLength - time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		// The player of seat 2 is here all the time.
		detach, err := b.Attach(t.Context(), 2, silent{})
		if err != nil {
			t.Fatal(err)
		}
		run(50 * time.Second) // Two decisions, or more.
		s.want(t, map[string]int{"bots_running": 1})
		if len(games) != 1 || games[0].Nation != b.nations[0] || games[0].Level != bots.CaretakerLevel || refused.Load() == 0 {
			t.Fatalf("games %+v, %d refused", games, refused.Load())
		}
		if seat := b.Seats()[0]; seat.Controller != store.ControllerHuman || seat.User != "someone" {
			t.Errorf("the seat is %+v", seat)
		}
		for _, c := range b.log() { // No declaration of war came through.
			if c.Seat != 1 || c.Source != store.SourceBot || strings.Contains(string(c.Payload), b.nations[1]) {
				t.Errorf("the log has %+v", c)
			}
		}

		slow.Store(true)
		for waited := time.Duration(0); !deciding.Load(); waited += match.TickLength {
			if waited > time.Minute {
				t.Fatalf("the caretaker has decided nothing in %v, with %d games", waited, len(games))
			}
			run(match.TickLength)
		}
		before := len(b.log())
		back, err := b.Attach(t.Context(), 1, silent{})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		s.want(t, map[string]int{"bots_running": 0}) // Without waiting for the next look.
		run(time.Minute)
		if n := len(b.log()); n != before {
			t.Errorf("%d commands after the player was back", n-before)
		}
		slow.Store(false)
		back()
		run(awayAfter*match.TickLength - time.Second)
		s.want(t, map[string]int{"bots_running": 0})
		run(30 * time.Second)
		s.want(t, map[string]int{"bots_running": 1})
		if len(games) != 2 {
			t.Errorf("%d games, want a new one after the visit", len(games))
		}

		b.sit("easy") // Nothing changes for the caretaker.
		run(5 * time.Second)
		s.stop()
		s.want(t, map[string]int{"bots_running": 0})
		detach()
		b.close(t)
		if text := s.logs.String(); text != "" {
			t.Errorf("the logs tell of the caretaker:\n%s", text)
		}
	})
}

type silent struct{}

func (silent) View(*vision.Feed, []match.Ran) {}
func (silent) Over(*pb.GameOver, []match.Ran) {}

// A caretaker that crashes says so in the logs, but not whose seat it is.
func TestLogsDoNotTellWhoIsAway(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		b := newTable(t)
		s := serve(t, b, func(c *Config) {
			c.Caretaker = brain(func(context.Context, bots.Turn) []*pb.Command { panic("a bug") })
		})
		run(awayAfter*match.TickLength + 20*time.Second)
		s.stop()
		b.close(t)
		text := s.logs.String()
		if !strings.Contains(text, "crashed") || strings.Contains(text, "seat=") || strings.Contains(text, "match=") {
			t.Errorf("logs:\n%s", text)
		}
	})
}

// A seat whose player leaves it for good gets the bot of its level, and no caretaker.
func TestACaretakerGivesWayToABot(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		b := newTable(t)
		var cared, played atomic.Int32
		s := serve(t, b, func(c *Config) {
			c.Caretaker = brain(func(context.Context, bots.Turn) []*pb.Command { cared.Add(1); return []*pb.Command{farm()} })
			c.Brain = brain(func(context.Context, bots.Turn) []*pb.Command { played.Add(1); return nil })
		})
		run(awayAfter*match.TickLength + 20*time.Second)
		if cared.Load() == 0 || played.Load() != 0 {
			t.Fatalf("%d and %d decisions", cared.Load(), played.Load())
		}
		b.sit(bots.CaretakerLevel, 1, 2)
		run(2 * time.Second)
		before := cared.Load()
		run(20 * time.Second)
		if cared.Load() != before || played.Load() == 0 {
			t.Errorf("%d decisions of caretakers after the seats had passed on, and %d of bots", cared.Load()-before, played.Load())
		}
		s.want(t, map[string]int{"bots_running": 2})
		s.stop()
		b.close(t)
		if kernel.Tick(b.log()[0].Tick) < awayAfter {
			t.Error("the first command came too early")
		}
	})
}
