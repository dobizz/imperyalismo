package trial_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// resignsAt is a brain that gives up at a tick and does nothing else.
func resignsAt(tick uint32) bots.New {
	return func(bots.Game) bots.Brain {
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command {
			if turn.View.GetTick() < tick {
				return nil
			}
			return []*pb.Command{{Intention: &pb.Command_Resign{Resign: &pb.Resign{}}}}
		})
	}
}

func play(t *testing.T, config trial.Config) trial.Report {
	t.Helper()
	m := start(t, config)
	if err := m.Play(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := m.Report()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The report of a match whose time is up follows the rules of package victory: the best score wins, and who lost comes
// after all others, the later the better, without points.
func TestReportOfATimedMatch(t *testing.T) {
	t.Parallel()
	const end = 2 * kernel.Tick(kernel.Economy)
	r := play(t, trial.Config{Content: load(t), Seed: seed(1), Days: 7, EndTick: end, Seats: []trial.Seat{
		{Nation: "portugal", Brain: resignsAt(100), Level: "insane"},
		{Nation: "japan", Brain: planner.New, Level: "insane"},
		{Nation: "austria", Brain: resignsAt(200), Level: "insane"},
		{Nation: "england", Brain: planner.New, Level: "hard"},
	}})
	if r.EndedBy != "time" || r.Tick != end || r.Winner == "" || r.Winner != r.Ranking[0].Nation || len(r.Hash) != 64 {
		t.Errorf("report %+v", r)
	}
	if len(r.Seats) != 4 || r.Seats[3].Nation != "england" || r.Seats[3].Seat != 4 || r.Seats[3].Level != "hard" || r.Seats[0].Orders.Given != 1 {
		t.Errorf("seats %+v", r.Seats)
	}
	if len(r.Ranking) != 4 || r.Ranking[2].Nation != "austria" || r.Ranking[3].Nation != "portugal" {
		t.Fatalf("ranking %+v", r.Ranking)
	}
	for i, x := range r.Ranking {
		if x.Rank != i+1 || x.Total != x.Economy+x.Diplomacy+x.Military || (x.Total == 0) != (i > 1) ||
			x.Nation != r.Seats[x.Seat-1].Nation || x.Level != r.Seats[x.Seat-1].Level || i > 0 && x.Total > r.Ranking[i-1].Total {
			t.Errorf("place %d: %+v", i+1, x)
		}
		// Only who is still in the game is measured.
		if (x.Measures == nil) != (i > 1) || x.Measures != nil && (x.Measures.NetWorth <= 0 || x.Measures.Reputation != 70) {
			t.Errorf("measures of place %d: %+v", i+1, x.Measures)
		}
	}
	if len(r.Losses) != 2 || r.Losses[0].Nation != "portugal" || r.Losses[1].Nation != "austria" ||
		r.Losses[0].Route != "resigned" || r.Losses[0].Tick < 100 || r.Losses[1].Tick < 200 || r.Losses[1].Tick > 210 {
		t.Errorf("losses %+v", r.Losses)
	}
	text, err := json.Marshal(r.Losses[0])
	if err != nil || string(text[:34]) != `{"seat":1,"nation":"portugal","rou` {
		t.Errorf("as JSON %s, %v", text, err)
	}
}

// A report tells what a bot ordered and what it had, but not what a nation without a bot did.
func TestReportOfTheChoices(t *testing.T) {
	t.Parallel()
	busy := func(bots.Game) bots.Brain {
		done := false
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command {
			if done || turn.View.GetTick() < uint32(kernel.Economy) {
				return nil
			}
			done = true
			return []*pb.Command{
				{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{Good: "timber", Side: pb.OfferSide_OFFER_SIDE_SELL, Quantity: 20000, Price: 900}}},
				{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: "japan", Terms: []*pb.TreatyTerm{
					{Term: &pb.TreatyTerm_Embassy{Embassy: &pb.TreatyEmbassy{Hours: 24}}},
				}}}},
				{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: "japan"}}},
				{Intention: &pb.Command_SubsidizeMinorNation{SubsidizeMinorNation: &pb.SubsidizeMinorNation{Nation: "scotland"}}},
				{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: "lisbon", Unit: "pikemen"}}},
				{Intention: &pb.Command_QueueResearch{QueueResearch: &pb.QueueResearch{Technology: "printing_press"}}},
			}
		})
	}
	r := play(t, trial.Config{Content: load(t), Seed: seed(1), Days: 7, EndTick: 5 * kernel.Tick(kernel.Economy), Seats: []trial.Seat{
		{Nation: "portugal", Brain: busy, Level: "insane"}, {Nation: "japan"},
	}})
	c := r.Seats[0].Choices
	if c.Offers != 1 || c.Proposals != 1 || c.Wars != 1 || c.Payments != 1 || c.Recruits != 1 || c.Studies != 1 {
		t.Errorf("orders %+v", c)
	}
	if c.Offered <= 5 || c.Offered >= 20 || c.Provinces == 0 || c.Technologies == 0 || c.Sales != 0 || c.Treaties != 0 {
		t.Errorf("what it had %+v", c)
	}
	if r.Seats[1].Choices != (trial.Choices{}) {
		t.Errorf("a nation without a bot chose %+v", r.Seats[1].Choices)
	}
}

func TestReportOfALastNation(t *testing.T) {
	t.Parallel()
	set := load(t)
	r := play(t, trial.Config{Content: set, Seed: seed(1), Days: 7, EndTick: 1000, Seats: []trial.Seat{
		{Nation: "portugal", Brain: resignsAt(20), Level: "insane"}, {Nation: "japan"},
	}})
	if r.EndedBy != "last_nation" || r.Winner != "japan" || r.Tick < 20 || r.Tick > 30 || len(r.Losses) != 1 || r.Losses[0].Tick != r.Tick {
		t.Errorf("report %+v", r)
	}
	alone := play(t, trial.Config{Content: set, Seed: seed(1), Days: 7, EndTick: 1000, Seats: []trial.Seat{
		{Nation: "portugal", Brain: resignsAt(20), Level: "insane"},
	}})
	if alone.EndedBy != "nobody" || alone.Winner != "" || len(alone.Ranking) != 1 {
		t.Errorf("report of a nation alone %+v", alone)
	}
}

func TestPlayStops(t *testing.T) {
	t.Parallel()
	set := load(t)
	m := start(t, trial.Config{Content: set, Seed: seed(1), Seats: []trial.Seat{{Nation: "kongo"}}})
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := m.Play(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Play() = %v", err)
	}
	if r, err := m.Report(); err != nil || r.EndedBy != "" || r.Tick != 0 || r.Losses == nil {
		t.Errorf("report before the end %+v, %v", r, err)
	}
	broken := errors.New("broken")
	m = start(t, trial.Config{Content: set, Seed: seed(1), Seats: []trial.Seat{{Nation: "kongo", Level: "insane", Brain: func(bots.Game) bots.Brain {
		return think(func(context.Context, bots.Turn) []*pb.Command { panic(broken) })
	}}}})
	if err := m.Play(t.Context()); err == nil || errors.Is(err, context.Canceled) {
		t.Errorf("Play() with a broken brain = %v", err)
	}
	if _, err := trial.New(trial.Config{Content: set, Seed: seed(1), EndTick: -1, Seats: []trial.Seat{{Nation: "kongo"}}}); err == nil {
		t.Error("a trial ends before it starts")
	}
}

// The views that the bots get share what is the same with earlier ones, so no brain may change them.
func TestThePlannerLeavesItsViewAlone(t *testing.T) {
	t.Parallel()
	checks := 0
	careful := func(g bots.Game) bots.Brain {
		brain := planner.New(g)
		return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
			before := proto.CloneOf(turn.View)
			commands := brain.Decide(ctx, turn)
			if checks++; !proto.Equal(before, turn.View) {
				t.Errorf("the planner of %s changed its view at tick %d", g.Nation, turn.View.GetTick())
			}
			return commands
		})
	}
	a := fight(t, 1,
		trial.Seat{Nation: "castile_and_aragon", Brain: careful, Level: "hard"}, trial.Seat{Nation: "portugal", Brain: careful, Level: "hard"},
	)
	a.put("castile_and_aragon", "valladolid", "pikemen", 8)
	a.put("portugal", "porto", "pikemen", 3)
	a.war("castile_and_aragon", "portugal")
	run(t, a.Trial, 2*hour/3)
	if checks < 500 {
		t.Errorf("only %d decisions", checks)
	}
}
