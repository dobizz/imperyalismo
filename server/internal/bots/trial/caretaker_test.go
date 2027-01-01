package trial_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// away is a nation whose player goes away in some situation, and which a caretaker looks after then, or nobody.
type away struct {
	situation string
	number    int
	// played is for how many ticks a bot plays the nation first, as its player, and cared how long the player is away.
	played, cared int
	caretaker     bool
}

// situations are what may happen to a nation while its player is away. In all of them two neighbours play.
var situations = []string{"calm", "war", "conference", "offers", "call", "debts", "debts at war", "never came"}

// fate is what became of such a nation.
type fate struct {
	standing
	start    standing
	lost     []string // Provinces that others got.
	ceded    int      // Those that went to others in any other way.
	occupied int      // Minutes, for each province that an enemy held.
	soldiers int      // Units at the end.
	attacked int      // Wars that others declared on it.
	offers   int      // Proposals and conferences that asked for land, independence or a war.
	calls    int
	fell     bool // It lost the game. What becomes of its land then is no longer up to anybody.
}

func (f *fate) String() string {
	return fmt.Sprintf("%s\nfell %v, lost %v, occupied for %d min, %d units, attacked %d times, %d bad offers, %d calls to arms", &f.standing, f.fell, f.lost, f.occupied, f.soldiers, f.attacked, f.offers, f.calls)
}

// neighbours returns the nations that start nearest to one.
func neighbours(set *content.Set, nation string, count int) []string {
	capital := func(key string) (col, row int64) {
		n, _ := set.Nations.Get(key)
		p, _ := set.Map.Get(string(n.Capital))
		return p.Town.Col, p.Town.Row
	}
	col, row := capital(nation)
	apart := func(key string) int64 {
		c, r := capital(key)
		return (c-col)*(c-col) + (r-row)*(r-row)
	}
	list := slices.DeleteFunc(nations(set), func(key string) bool { return key == nation })
	slices.SortStableFunc(list, func(a, b string) int { return cmp.Compare(apart(a), apart(b)) })
	return list[:count]
}

func proposes(nation string, terms ...*pb.TreatyTerm) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: nation, Terms: terms}}}
}

// bully is a strong bot that also asks its victim for land and submission again and again, with and without a war. In
// one it may also send its whole army there without a thought.
func bully(victim string, land []string, marches bool) bots.New {
	money := func(payer pb.TreatySide, ducats int64) *pb.TreatyTerm {
		return &pb.TreatyTerm{Term: &pb.TreatyTerm_Payment{Payment: &pb.TreatyPayment{Payer: payer, Asset: &pb.TreatyPayment_Money{Money: ducats * 1000}}}}
	}
	peace := &pb.TreatyTerm{Term: &pb.TreatyTerm_Peace{Peace: &pb.TreatyPeace{}}}
	submit := &pb.TreatyTerm{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: pb.TreatySide_TREATY_SIDE_OTHER, TributePercent: 5}}}
	atWar := [][]*pb.TreatyTerm{{peace, submit}, {peace, submit, money(pb.TreatySide_TREATY_SIDE_SENDER, 50)}, {peace, money(pb.TreatySide_TREATY_SIDE_OTHER, 20)}}
	atPeace := [][]*pb.TreatyTerm{
		{submit, money(pb.TreatySide_TREATY_SIDE_SENDER, 50)},
		{{Term: &pb.TreatyTerm_Alliance{Alliance: &pb.TreatyAlliance{Hours: 72}}}, money(pb.TreatySide_TREATY_SIDE_SENDER, 50)},
		{{Term: &pb.TreatyTerm_DefensivePact{DefensivePact: &pb.TreatyDefensivePact{Hours: 72}}}, money(pb.TreatySide_TREATY_SIDE_SENDER, 10)},
		{money(pb.TreatySide_TREATY_SIDE_OTHER, 10)},
	}
	return func(g bots.Game) bots.Brain {
		brain, army, hours := planner.New(g), march(land...)(g), 0
		return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
			fights := slices.ContainsFunc(turn.View.GetWarfare().GetWars(), func(w *pb.War) bool {
				pair := []string{w.GetAggressor(), w.GetDefender()}
				return slices.Contains(pair, victim) && slices.Contains(pair, g.Nation)
			})
			commands := brain.Decide(ctx, turn)
			if fights && marches {
				commands = append(slices.DeleteFunc(commands, func(c *pb.Command) bool { return c.GetMoveUnits() != nil }), army.Decide(ctx, turn)...)
			}
			if int(turn.View.GetTick())/hour < hours {
				return commands
			}
			hours = int(turn.View.GetTick())/hour + 1
			for _, x := range turn.View.GetTreaties().GetTreaties() {
				if x.GetNation() == victim && x.GetProposed() && !x.GetSigned() {
					commands = append(commands, &pb.Command{Intention: &pb.Command_CloseTreatyProposal{
						CloseTreatyProposal: &pb.CloseTreatyProposal{Nation: victim, Number: x.GetNumber()},
					}})
				}
			}
			list := atPeace
			if fights {
				list = atWar
				commands = append(commands, &pb.Command{Intention: &pb.Command_OpenConference{OpenConference: &pb.OpenConference{Nation: victim}}},
					&pb.Command{Intention: &pb.Command_SetDemands{SetDemands: &pb.SetDemands{Nation: victim, Provinces: land}}})
			}
			return append(commands, proposes(victim, list[hours%len(list)]...))
		})
	}
}

// partner is a bot that first offers a nation a defensive pact, and may call it to arms later.
func partner(nation string) bots.New {
	return func(g bots.Game) bots.Brain {
		brain, asked := planner.New(g), false
		return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
			commands := brain.Decide(ctx, turn)
			if !asked {
				asked = true
				commands = append(commands, proposes(nation, &pb.TreatyTerm{Term: &pb.TreatyTerm_DefensivePact{DefensivePact: &pb.TreatyDefensivePact{Hours: 168}}}))
			}
			return commands
		})
	}
}

// attacker does nothing but declare war on a nation from some tick on.
func attacker(on string, from int) bots.New {
	return func(bots.Game) bots.Brain {
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command {
			if len(turn.View.GetWarfare().GetWars()) > 0 || int(turn.View.GetTick()) < from {
				return nil
			}
			return []*pb.Command{{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: on}}}}
		})
	}
}

// signer plays like a bot of a level and signs the pact that its partner offers.
func signer(with string) bots.New {
	return func(g bots.Game) bots.Brain {
		brain := planner.Neutral(g)
		return think(func(ctx context.Context, turn bots.Turn) (commands []*pb.Command) {
			for _, x := range turn.View.GetTreaties().GetTreaties() {
				if x.GetNation() == with && !x.GetProposed() && !x.GetSigned() {
					commands = append(commands, &pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: with, Number: x.GetNumber()}}})
				}
			}
			for _, c := range brain.Decide(ctx, turn) {
				if d := c.GetDeclareWar(); d == nil && c.GetCloseTreatyProposal() == nil {
					commands = append(commands, c)
				}
			}
			return commands
		})
	}
}

// watch notes what a caretaker wants to do, before the driver looks at it, and what it is offered.
func (f *fate) watch(t *testing.T, name string, start bots.New) bots.New {
	return func(g bots.Game) bots.Brain {
		brain, seen := start(g), map[string]bool{}
		once := func(key string, count *int) {
			if !seen[key] {
				seen[key] = true
				*count++
			}
		}
		return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
			for _, x := range turn.View.GetTreaties().GetTreaties() {
				for _, c := range x.GetClauses() {
					if term := c.GetTerm(); !x.GetProposed() && !x.GetSigned() && (term.GetVassalage() != nil || term.GetAlliance() != nil || term.GetDefensivePact() != nil) {
						once(fmt.Sprint(x.GetNation(), x.GetNumber()), &f.offers)
					}
				}
			}
			for _, c := range turn.View.GetPeaceTalks().GetConferences() {
				if c.GetNation() == g.Nation {
					once(fmt.Sprint("conference ", c.GetEndTick()), &f.offers)
				}
			}
			for _, c := range turn.View.GetObligations().GetCalls() {
				if c.GetReceived() {
					once(fmt.Sprint("call ", c.GetNation(), c.GetEnemy()), &f.calls)
				}
			}
			commands := brain.Decide(ctx, turn)
			for _, c := range commands {
				switch o := c.GetIntention().(type) {
				case *pb.Command_DeclareWar, *pb.Command_AnswerCall, *pb.Command_BreakTreaty, *pb.Command_Resign, *pb.Command_ReleaseVassal,
					*pb.Command_CounterTreaty, *pb.Command_SetDemands, *pb.Command_OpenConference:
					t.Errorf("%s: the caretaker wants to give %v", name, c)
				case *pb.Command_AnswerConference:
					if o.AnswerConference.GetAccept() {
						t.Errorf("%s: the caretaker accepts a conference", name)
					}
				}
			}
			return commands
		})
	}
}

// play lets a nation live through a situation, and checks in every tick that it starts no war and gives up no land.
func (x away) play(ctx context.Context, t *testing.T, set *content.Set) (*fate, error) {
	list := nations(set)
	nation := list[(x.number+x.number/len(situations))%len(list)] // Shifted, or each situation would see the same few nations.
	near := neighbours(set, nation, 3)
	name := fmt.Sprintf("%d, %s, %s", x.number, nation, x.situation)
	n, _ := set.Nations.Get(nation)
	var land []string
	for _, p := range n.Provinces {
		if p != n.Capital && len(land) < 2 {
			land = append(land, string(p))
		}
	}
	level := levels[x.number%len(levels)]
	seats := []trial.Seat{
		{Nation: nation, Brain: planner.Neutral, Level: level},
		{Nation: near[0], Brain: planner.New, Level: "medium"},
		{Nation: near[1], Brain: planner.New, Level: "hard"},
		{Nation: near[2], Brain: planner.New, Level: "medium"},
	}
	hostile := x.situation == "war" || x.situation == "conference" || x.situation == "debts at war"
	if hostile || x.situation == "offers" {
		seats[1] = trial.Seat{Nation: near[0], Brain: bully(nation, land, x.number%2 == 1), Level: "hard"}
	}
	if x.situation == "call" {
		seats[0].Brain, seats[1].Brain, seats[2].Brain = signer(near[0]), partner(nation), attacker(near[0], x.played+1)
	}
	if x.situation == "never came" {
		seats[0].Brain = nil
	}
	a := arena{start(t, trial.Config{Content: set, Seed: seed(3000 + x.number), Seats: seats, Days: 7}), t}
	id := a.id(nation)
	for range x.played {
		if err := a.Step(); err != nil {
			return nil, err
		}
	}

	f := &fate{}
	next := trial.Seat{Nation: nation, Level: bots.CaretakerLevel, Caretaker: true}
	if x.caretaker {
		next.Brain = f.watch(t, name, planner.Caretaker)
	}
	if err := a.Pass(1, next); err != nil {
		return nil, err
	}
	if _, fallen := a.Fall(1); fallen {
		return nil, errors.New("the nation fell before its player went away")
	}
	x.prepare(a, nation, near)

	before := map[world.NationID]bool{}
	for w := range a.State().Wars.All() {
		before[w.Aggressor], before[w.Defender] = before[w.Aggressor] || w.Defender == id, before[w.Defender] || w.Aggressor == id
	}
	provinces := map[world.ProvinceID]world.Province{}
	remember := func() {
		clear(provinces)
		for p := range a.State().World.Provinces() {
			if p.Owner == id {
				provinces[p.ID] = p
			}
		}
	}
	remember()
	f.nation, f.start.nation = nation, nation
	f.start.look(a.Trial, 1)
	revision := a.State().Wars.Revision()
	for i := 1; i <= x.cared; i++ {
		if err := cmp.Or(a.Step(), ctx.Err()); err != nil {
			return nil, err
		}
		if a.State().Wars.Revision() != revision {
			revision = a.State().Wars.Revision()
			for w := range a.State().Wars.All() {
				if w.Aggressor == id && !before[w.Defender] {
					t.Errorf("%s: it declared war at tick %d", name, w.Since)
					before[w.Defender] = true
				}
				if w.Defender == id && !before[w.Aggressor] {
					f.attacked++
					before[w.Aggressor] = true
				}
			}
		}
		if lord := a.State().Treaties.Overlord(id); lord != 0 {
			return f, fmt.Errorf("it became a vassal at tick %d", a.Tick())
		}
		for key, was := range provinces {
			p, _ := a.State().World.Province(key)
			if p.Owner == id {
				continue
			}
			f.lost = append(f.lost, p.Key)
			if was.Occupier == p.Owner && a.Tick()-was.Since >= a.State().Wars.TransferAfter() {
				continue // It was conquered.
			}
			if f.ceded++; x.caretaker { // Silence cedes land too, so a nation without anybody does that.
				t.Errorf("%s: it ceded %s at tick %d", name, p.Key, a.Tick())
			}
		}
		if _, f.fell = a.Fall(1); f.fell {
			break
		}
		if len(f.lost) > 0 || i%int(kernel.Economy) == 0 {
			remember()
		} else {
			for key := range provinces { // For who occupies it.
				provinces[key], _ = a.State().World.Province(key)
			}
		}
		if i%int(kernel.Economy) == 0 {
			f.look(a.Trial, 1)
			for _, p := range provinces {
				if p.Occupier != 0 {
					f.occupied++
				}
			}
		}
	}
	f.soldiers = len(a.army(nation))
	if o := a.Orders(1); x.caretaker && o.Refused > 5+o.Given/20 {
		t.Errorf("%s: %+v", name, o)
	}
	return f, nil
}

// prepare brings a nation into its situation, right after its player has gone.
func (x away) prepare(a arena, nation string, near []string) {
	n, _ := a.State().World.Content().Nations.Get(nation)
	capital := func(key string) string {
		n, _ := a.State().World.Content().Nations.Get(key)
		return string(n.Capital)
	}
	declare := func(aggressor, defender string) {
		if a.State().Wars.AtWar(a.id(aggressor), a.id(defender)) {
			return
		}
		if err := a.State().Treaties.DeclareWar(a.Tick(), a.State().Ledger, a.State().Relations, a.id(aggressor), a.id(defender)); err != nil {
			a.t.Fatal(err)
		}
		a.war(aggressor, defender)
	}
	switch x.situation {
	case "war", "conference", "debts at war":
		declare(near[0], nation)
		a.put(nation, string(n.Capital), "pikemen", 3)
		a.put(near[0], capital(near[0]), "pikemen", 6+x.number%4*8)
	}
	if x.situation == "conference" {
		for range 12 {
			a.State().Wars.Felled(a.id(near[0]), a.id(nation), 1_000_000)
		}
		if p := a.province(string(n.Provinces[len(n.Provinces)-1])); p.Key != string(n.Capital) && p.Owner == a.id(nation) && p.Occupier == 0 {
			if err := a.State().World.Occupy(p.ID, a.id(near[0]), a.Tick()); err != nil {
				a.t.Fatal(err)
			}
		}
	}
	if strings.HasPrefix(x.situation, "debts") {
		a.put(nation, string(n.Capital), "pikemen", 60) // More than any nation can pay.
		if err := a.State().Ledger.Move(economy.Transfer{
			From: economy.NationAccount(a.id(nation)), Asset: economy.Money, Reason: economy.Construction,
			Amount: a.State().Ledger.Balance(economy.NationAccount(a.id(nation)), economy.Money) * 9 / 10,
		}); err != nil {
			a.t.Fatal(err)
		}
	}
}

// Whatever happens while a player is away, the caretaker never declares war or cedes land. The long version of this is
// TestFiftyCaretakers. Only there a war lasts long enough for a conference.
func TestTheCaretakerNeverDeclaresWarOrCedesLand(t *testing.T) {
	set := load(t)
	for i, situation := range situations {
		t.Run(situation, func(t *testing.T) {
			t.Parallel()
			x := away{situation: situation, number: 9 * i, played: hour, cared: hour, caretaker: true}
			if situation == "offers" {
				x.cared = 3 * hour // The other needs time to come up with them.
			}
			f, err := x.play(t.Context(), t, set)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("\n%s\n%v", heading, f)
			if f.fell || f.orders.Given == 0 && strings.Contains(situation, "debts") {
				t.Error("it did not do its work")
			}
			if situation == "offers" && f.offers == 0 || situation == "call" && f.calls == 0 {
				t.Error("nobody asked it for anything")
			}
		})
	}
}

// TestFiftyCaretakers runs 50 matches in which a player goes away on the first day and stays away, each once with a caretaker
// and once with nobody. BOT_CARETAKER_DAYS turns it on and says for how many days they are away, and BOT_CARETAKER_RUNS how many
// matches there are.
func TestFiftyCaretakers(t *testing.T) {
	text := os.Getenv("BOT_CARETAKER_DAYS")
	if text == "" {
		t.Skip("set BOT_CARETAKER_DAYS, or run make bot-caretaker")
	}
	days, err := strconv.Atoi(text)
	if err != nil || days < 1 {
		t.Fatalf("BOT_CARETAKER_DAYS=%s", text)
	}
	runs := 50
	if text = os.Getenv("BOT_CARETAKER_RUNS"); text != "" {
		if runs, err = strconv.Atoi(text); err != nil || runs < 1 {
			t.Fatalf("BOT_CARETAKER_RUNS=%s", text)
		}
	}
	set := load(t)
	fates := make([][2]*fate, runs)
	places := make(chan struct{}, min(4, runtime.GOMAXPROCS(0)))
	done := make(chan struct{})
	for i := range 2 * runs {
		go func() {
			defer func() { done <- struct{}{} }()
			places <- struct{}{}
			defer func() { <-places }()
			x := away{situation: situations[i/2%len(situations)], number: i / 2, played: []int{1, 3, 8, 24}[i/2%7%4] * hour, cared: days * day, caretaker: i%2 == 0}
			if x.situation == "never came" {
				x.played = 72 * hour
			}
			began := time.Now()
			f, err := x.play(t.Context(), t, set)
			if err != nil {
				t.Errorf("%d, %s: %v", x.number, x.situation, err)
				return
			}
			fates[i/2][i%2] = f
			progress("%d, %s, caretaker %v in %s\n%v", x.number, x.situation, x.caretaker, time.Since(began).Round(time.Second), f)
		}()
	}
	for range 2 * runs {
		<-done // Ends without a limit: these matches take as long as they take, and the run has a limit of its own.
	}
	type sum struct{ hungry, indebted, insolvent, fell, occupied, lost, ceded, soldiers int }
	sums := map[string]*[2]sum{}
	for i, pair := range fates {
		for who, f := range pair {
			if f == nil {
				continue
			}
			for _, key := range []string{situations[i%len(situations)], "all"} {
				if sums[key] == nil {
					sums[key] = &[2]sum{}
				}
				s := &sums[key][who]
				s.hungry, s.indebted, s.insolvent = s.hungry+f.hungry, s.indebted+f.indebted, s.insolvent+f.insolvent
				s.lost, s.ceded = s.lost+len(f.lost), s.ceded+f.ceded
				s.occupied, s.soldiers = s.occupied+f.occupied, s.soldiers+f.soldiers
				if f.fell {
					s.fell++
				}
			}
		}
	}
	var table strings.Builder
	for _, key := range append(slices.Clone(situations), "all") {
		for who, name := range []string{"caretaker", "nobody"} {
			if sums[key] == nil {
				continue
			}
			s := sums[key][who]
			_, _ = fmt.Fprintf(&table, "\n| %s | %s | %d | %d | %d | %d | %d | %d | %d | %d |", key, name, s.hungry, s.indebted, s.insolvent, s.fell,
				s.occupied, s.lost, s.ceded, s.soldiers)
		}
	}
	progress("%d matches, %d days\n| Situation | Who | Hungry (min) | In debt (min) | Insolvent (min) | Lost the game | Occupied (min) | Provinces lost | Of these ceded | Units left |\n"+
		"| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |%s", runs, days, table.String())
	// Losing the game is only in the table: silence buys peace with land in a conference, which a caretaker must not do.
	if all := sums["all"]; all != nil && (all[0].lost > all[1].lost || all[0].hungry > all[1].hungry) {
		t.Error("the nations would do better without a caretaker")
	}
}
