package trial_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// record is what the bots of a match did with each other, as far as their commands tell.
type record struct {
	did map[string]int // The commands of diplomacy that were accepted, by kind.
	// refused has the ones of any kind that were not, and repeated those that came again within an hour.
	refused  []string
	repeated int
	kinds    map[string]int // The terms of the treaties in force that somebody has seen, by kind.
}

// listen returns a brain that notes what another one does.
func (r *record) listen(start bots.New) bots.New {
	if r.did == nil {
		r.did, r.kinds = map[string]int{}, map[string]int{}
	}
	return func(g bots.Game) bots.Brain {
		brain, last, seen := start(g), map[string]uint32{}, map[string]bool{}
		return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
			for _, x := range turn.Results {
				kind := strings.TrimPrefix(fmt.Sprintf("%T", x.Command.GetIntention()), "*imperyalismov1.Command_")
				if x.Result.GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
					r.did[kind]++
					continue
				}
				what := fmt.Sprintf("%s %v: %v", g.Nation, x.Result.GetCode(), x.Command)
				if at, ok := last[what]; ok && turn.View.GetTick()-at < uint32(hour) {
					r.repeated++
				}
				last[what] = turn.View.GetTick()
				r.refused = append(r.refused, what)
			}
			for _, x := range turn.View.GetTreaties().GetTreaties() {
				key := fmt.Sprint(x.GetNation(), x.GetNumber())
				if !x.GetSigned() || seen[key] || x.GetNation() < g.Nation { // One of the two counts.
					continue
				}
				seen[key] = true
				for _, c := range x.GetClauses() {
					r.kinds[strings.TrimPrefix(fmt.Sprintf("%T", c.GetTerm().GetTerm()), "*imperyalismov1.TreatyTerm_")]++
				}
			}
			return brain.Decide(ctx, turn)
		})
	}
}

func (r *record) String() string {
	list := func(m map[string]int) string {
		var words []string
		for _, key := range slices.Sorted(maps.Keys(m)) {
			words = append(words, fmt.Sprintf("%s %d", key, m[key]))
		}
		return strings.Join(words, ", ")
	}
	talk := maps.Clone(r.did)
	maps.DeleteFunc(talk, func(kind string, _ int) bool {
		return !slices.Contains([]string{
			"ProposeTreaty", "CounterTreaty", "AcceptTreaty", "CloseTreatyProposal", "DeclareWar", "AnswerCall", "OpenConference",
			"SetDemands", "AnswerConference", "SubsidizeMinorNation", "ChooseEvent",
		}, kind)
	})
	return fmt.Sprintf("commands: %s\nterms in force: %s\nrefused: %d, repeated within an hour: %d", list(talk), list(r.kinds), len(r.refused), r.repeated)
}

// joined returns the minor nations that joined one, with it.
func (a arena) joined() (list []string) {
	for key, n := range a.State().World.Content().Nations.All() {
		if !n.Minor {
			continue
		}
		for _, p := range n.Provinces {
			if owner, _ := a.State().World.Nation(a.province(string(p)).Owner); owner.Key != key {
				list = append(list, key+" to "+owner.Key)
				break
			}
		}
	}
	return list
}

// endow gives a nation money, in ducats.
func (a arena) endow(nation string, ducats int64) {
	a.t.Helper()
	if err := a.State().Ledger.Move(economy.Transfer{
		To: economy.NationAccount(a.id(nation)), Asset: economy.Money, Amount: 1000 * kernel.Quantity(ducats), Reason: economy.Endowment,
	}); err != nil {
		a.t.Fatal(err)
	}
}

// A short match of seven bots, in which England has courted Scotland for long, and Castile attacks Portugal.
func TestBotsDealWithEachOther(t *testing.T) {
	t.Parallel()
	var r record
	var seats []trial.Seat
	for i, nation := range []string{"castile_and_aragon", "portugal", "england", "france", "austria", "venice", "poland_lithuania"} {
		seats = append(seats, trial.Seat{Nation: nation, Brain: r.listen(planner.New), Level: levels[i%len(levels)]})
	}
	a := fight(t, 7, seats...)
	english, scots := a.id("england"), a.id("scotland")
	a.endow("england", 6000)
	if err := a.State().Courts.SetSubsidy(english, scots, 200); err != nil {
		t.Fatal(err)
	}
	for range 23 {
		if err := a.State().Courts.Hour(a.State().Ledger, func(world.NationID, world.NationID) bool { return false }); err != nil {
			t.Fatal(err)
		}
	}
	a.put("castile_and_aragon", "valladolid", "pikemen", 10)
	a.put("portugal", "porto", "pikemen", 3)
	a.war("castile_and_aragon", "portugal")
	run(t, a.Trial, 5*hour)
	t.Logf("%v\njoined: %v", &r, a.joined())
	if r.kinds["Embassy"] == 0 || r.kinds["DefensivePact"]+r.kinds["NonAggressionPact"] == 0 {
		t.Error("no treaties were signed")
	}
	if a.State().Wars.AtWar(a.id("castile_and_aragon"), a.id("portugal")) {
		t.Error("the war goes on")
	}
	if !slices.Contains(a.joined(), "scotland to england") {
		t.Error("Scotland did not join")
	}
	if len(r.refused) > 2 || r.repeated > 0 {
		t.Errorf("refused: %q", r.refused)
	}
}
