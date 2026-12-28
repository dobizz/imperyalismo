package trial_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// arena is a trial in which a test sets up a war.
type arena struct {
	*trial.Trial
	t *testing.T
}

func fight(t *testing.T, number int, seats ...trial.Seat) arena {
	t.Helper()
	return arena{start(t, trial.Config{Content: load(t), Seed: seed(number), Days: 7, Seats: seats}), t}
}

func (a arena) id(nation string) world.NationID {
	a.t.Helper()
	for n := range a.State().World.Nations() {
		if n.Key == nation {
			return n.ID
		}
	}
	a.t.Fatalf("no nation %s", nation)
	return 0
}

func (a arena) province(key string) world.Province {
	a.t.Helper()
	for p := range a.State().World.Provinces() {
		if p.Key == key {
			return p
		}
	}
	a.t.Fatalf("no province %s", key)
	return world.Province{}
}

func (a arena) town(province string) world.Hex {
	a.t.Helper()
	town, _ := a.State().World.Town(a.province(province).Town)
	return town.Hex
}

// put gives a nation units in a town.
func (a arena) put(nation, province, kind string, count int) {
	a.t.Helper()
	for range count {
		if _, err := a.State().Military.AddUnit(a.State().World, a.id(nation), kind, a.town(province)); err != nil {
			a.t.Fatal(err)
		}
	}
}

func (a arena) war(aggressor, defender string) {
	a.t.Helper()
	if err := a.State().Wars.Declare(a.Tick(), a.id(aggressor), a.id(defender), true); err != nil {
		a.t.Fatal(err)
	}
}

// holder returns the key of the nation that holds a town.
func (a arena) holder(province string) string {
	n, _ := a.State().World.Nation(a.province(province).Holder())
	return n.Key
}

// army returns the land units of a nation.
func (a arena) army(nation string) (list []world.Unit) {
	id := a.id(nation)
	for u := range a.State().World.Units() {
		if kind, _ := a.State().World.Content().Units.Get(u.Type); u.Owner == id && kind.Class != "" && !kind.Naval() {
			list = append(list, u)
		}
	}
	return list
}

func (a arena) show(nations ...string) {
	for _, n := range nations {
		where := map[string]int{}
		for _, u := range a.army(n) {
			at := "the field"
			for p := range a.State().World.Provinces() {
				if town, ok := a.State().World.Town(p.Town); ok && !p.Sea && town.Hex.Distance(u.Hex) <= 1 {
					at = p.Key
				}
			}
			where[at]++
		}
		held := []string{}
		for p := range a.State().World.Provinces() {
			if h, _ := a.State().World.Nation(p.Occupier); p.Occupier != 0 && h.Key == n {
				held = append(held, p.Key)
			}
		}
		a.t.Logf("%5d min %s: %v, occupies %v", int(a.Tick())/int(kernel.Economy), n, where, held)
	}
}

// march is a scripted attacker: at its first turn it sends every unit to the town that is nearest among some, and
// again whatever has stopped somewhere else.
func march(targets ...string) bots.New {
	return func(g bots.Game) bots.Brain {
		return think(func(_ context.Context, turn bots.Turn) (list []*pb.Command) {
			orders := map[string][]uint64{}
			for _, u := range turn.View.GetUnits() {
				if u.GetOwner() != g.Nation || u.GetRouted() || u.GetOrder() != nil {
					continue
				}
				best, least := "", int64(1<<60)
				for _, key := range targets {
					p, _ := g.Content.Map.Get(key)
					dx, dy := p.Town.Col-int64(u.GetColumn()), p.Town.Row-int64(u.GetRow())
					if d := dx*dx + dy*dy; d < least {
						best, least = key, d
					}
				}
				if least > 2 {
					orders[best] = append(orders[best], u.GetId())
				}
			}
			for _, key := range targets {
				if p, _ := g.Content.Map.Get(key); len(orders[key]) > 0 {
					list = append(list, &pb.Command{Intention: &pb.Command_MoveUnits{MoveUnits: &pb.MoveUnits{
						Units: orders[key], Column: uint32(p.Town.Col), Row: uint32(p.Town.Row), Attack: true, //nolint:gosec // On the map.
					}}})
				}
			}
			return list
		})
	}
}

// Castile marches on a border town of Portugal and one of France with the same force. Both have the same garrisons, but
// only one of them has a brain.
func TestItDefendsAgainstAnAttack(t *testing.T) {
	t.Parallel()
	a := fight(t, 1,
		trial.Seat{Nation: "castile_and_aragon", Brain: march("evora", "toulouse"), Level: "medium"},
		trial.Seat{Nation: "portugal", Brain: planner.New, Level: "medium"}, trial.Seat{Nation: "france"},
	)
	a.put("castile_and_aragon", "seville", "pikemen", 4)
	a.put("castile_and_aragon", "zaragoza", "pikemen", 4)
	for nation, towns := range map[string][]string{"portugal": {"evora", "lisbon", "porto"}, "france": {"toulouse", "paris", "lyon"}} {
		for i, province := range towns {
			a.put(nation, province, "pikemen", 1+min(i, 1)*2)
		}
	}
	a.war("castile_and_aragon", "portugal")
	a.war("castile_and_aragon", "france")
	for i := range 16 {
		run(t, a.Trial, hour/4)
		if i%2 == 0 {
			a.show("castile_and_aragon", "portugal", "france")
		}
		if a.holder("evora") != "portugal" {
			t.Fatal("the town fell")
		}
	}
	t.Logf("%+v", a.Orders(2))
	if a.holder("toulouse") != "castile_and_aragon" {
		t.Error("the nation without a brain held out too")
	}
	left := slices.DeleteFunc(a.army("castile_and_aragon"), func(u world.Unit) bool { return u.Hex.Distance(a.town("evora")) > 3 })
	if len(left) > 0 || len(a.army("portugal")) < 5 {
		t.Errorf("%d attackers are still there, and %d defenders are left", len(left), len(a.army("portugal")))
	}
}

// near returns how many units are within some hexes of a town.
func (a arena) near(units []world.Unit, province string, hexes int) (count int) {
	for _, u := range units {
		if u.Hex.Distance(a.town(province)) <= hexes {
			count++
		}
	}
	return count
}

// The attacker is five times as strong. The town is lost, but not the army.
func TestItDoesNotThrowItsArmyAway(t *testing.T) {
	t.Parallel()
	a := fight(t, 2,
		trial.Seat{Nation: "castile_and_aragon", Brain: march("toulouse"), Level: "medium"},
		trial.Seat{Nation: "france", Brain: planner.New, Level: "medium"},
	)
	a.put("castile_and_aragon", "zaragoza", "pikemen", 30)
	a.put("france", "toulouse", "pikemen", 2)
	a.put("france", "bordeaux", "pikemen", 2)
	a.put("france", "paris", "pikemen", 2)
	a.war("castile_and_aragon", "france")
	for range 5 {
		run(t, a.Trial, hour/2)
		a.show("castile_and_aragon", "france")
		if len(a.army("castile_and_aragon")) < 30 {
			t.Error("the attacker lost units, so somebody fought it")
		}
		if n := a.near(a.army("france"), "toulouse", 1); n > 0 {
			t.Errorf("%d units are still at the town", n)
		}
	}
	if len(a.army("france")) < 5 {
		t.Errorf("%d of 6 units are left", len(a.army("france")))
	}
	if a.holder("toulouse") != "castile_and_aragon" || a.Orders(2).Refused > 0 {
		t.Errorf("%s holds the town, %+v", a.holder("toulouse"), a.Orders(2))
	}
}

// The army of the enemy stands at the border and does nothing.
func TestItDoesNotAttackWhoIsStronger(t *testing.T) {
	t.Parallel()
	a := fight(t, 3,
		trial.Seat{Nation: "castile_and_aragon"}, trial.Seat{Nation: "france", Brain: planner.New, Level: "medium"},
	)
	for _, province := range []string{"zaragoza", "barcelona", "valencia", "valladolid", "toledo"} {
		a.put("castile_and_aragon", province, "pikemen", 10)
	}
	a.put("france", "bordeaux", "pikemen", 6)
	a.war("france", "castile_and_aragon")
	for range 4 {
		run(t, a.Trial, hour/2)
		a.show("france")
		if len(a.army("castile_and_aragon")) < 50 {
			t.Error("the enemy lost units")
		}
	}
	if len(a.army("france")) < 5 {
		t.Errorf("%d units are left", len(a.army("france")))
	}
}

func TestItWinsAWar(t *testing.T) {
	t.Parallel()
	a := fight(t, 1,
		trial.Seat{Nation: "castile_and_aragon", Brain: planner.New, Level: "hard"}, trial.Seat{Nation: "portugal"},
	)
	a.put("castile_and_aragon", "valladolid", "pikemen", 8)
	a.put("portugal", "porto", "pikemen", 2)
	a.war("castile_and_aragon", "portugal")
	run(t, a.Trial, 5*hour/2)
	a.show("castile_and_aragon", "portugal")
	taken := 0
	for _, province := range []string{"lisbon", "porto", "evora", "lagos_algarve"} {
		if a.holder(province) == "castile_and_aragon" {
			taken++
		}
	}
	if taken == 0 || len(a.army("castile_and_aragon")) < 7 {
		t.Errorf("it took %d towns and has %d units", taken, len(a.army("castile_and_aragon")))
	}
	if a.near(a.army("castile_and_aragon"), "valladolid", 2) == 0 {
		t.Error("nobody guards the capital")
	}
}

// Without a cause a strong nation leaves its weak neighbour alone, unless it has a leaning to expansion. With one it goes
// to war and takes a town.
func TestItNeedsACauseForWar(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		brain        func(bots.Game) bots.Brain
		wronged, war bool
	}{
		"no cause":               {planner.Neutral, false, false},
		"a cause":                {planner.Neutral, true, true},
		"no cause but expansion": {planner.New, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := fight(t, 4,
				trial.Seat{Nation: "castile_and_aragon", Brain: c.brain, Level: "medium"}, trial.Seat{Nation: "portugal"},
			)
			a.put("castile_and_aragon", "valladolid", "pikemen", 36)
			if c.wronged {
				a.State().Wars.Wronged(a.Tick(), a.id("portugal"), a.id("castile_and_aragon"))
			}
			run(t, a.Trial, 3*hour)
			a.show("castile_and_aragon")
			if a.State().Wars.AtWar(a.id("castile_and_aragon"), a.id("portugal")) != c.war {
				t.Errorf("at war: %v", !c.war)
			}
			if a.Orders(1).Refused > 0 {
				t.Errorf("%+v", a.Orders(1))
			}
		})
	}
}

// Two bots fight for some hours, twice. Neither floods the match with orders.
func TestTwoBotsAtWar(t *testing.T) {
	t.Parallel()
	hashes := make([]kernel.Hash, 2)
	t.Run("matches", func(t *testing.T) {
		for i := range hashes {
			t.Run("", func(t *testing.T) {
				t.Parallel()
				a := fight(t, 5,
					trial.Seat{Nation: "castile_and_aragon", Brain: planner.New, Level: "insane"},
					trial.Seat{Nation: "france", Brain: planner.New, Level: "hard"},
				)
				a.put("castile_and_aragon", "valladolid", "pikemen", 6)
				a.put("castile_and_aragon", "seville", "galleys", 2)
				a.put("france", "paris", "archers", 8)
				a.war("castile_and_aragon", "france")
				for range 5 {
					run(t, a.Trial, hour)
					a.show("castile_and_aragon", "france")
				}
				for seat := kernel.Seat(1); seat <= 2; seat++ {
					o := a.Orders(seat)
					t.Logf("%+v", o)
					// One order in two minutes, where the first could give 300 in that time.
					if o.Given > 150 || o.Given < 20 || o.Refused > o.Given/20 || o.Most > 15 {
						t.Errorf("seat %d gave %+v", seat, o)
					}
				}
				hash, err := a.Hash()
				if err != nil {
					t.Fatal(err)
				}
				hashes[i] = hash
			})
		}
	})
	if hashes[0] != hashes[1] {
		t.Error("the same seed gave two matches")
	}
}

// This is for information, like the match of 16 bots for a day: how long decisions take while half of the bots are at war.
// BOT_TRIAL_DAYS turns it on.
func TestDecisionTimesAtWar(t *testing.T) {
	trialDays(t)
	seats := []string{
		"castile_and_aragon", "france", "portugal", "austria", "venice", "ottoman_empire", "mamluk_sultanate", "poland_lithuania",
		"muscovy", "ming_china", "joseon_korea", "japan", "denmark", "england", "delhi_sultanate", "vijayanagara",
	}
	type times struct {
		turns          int
		total, longest time.Duration
		all            []time.Duration
	}
	spent := make([]times, len(seats))
	config := make([]trial.Seat, len(seats))
	var r record
	for i, nation := range seats {
		config[i] = trial.Seat{Nation: nation, Level: "insane", Brain: r.listen(func(g bots.Game) bots.Brain {
			brain := planner.New(g)
			return think(func(ctx context.Context, turn bots.Turn) []*pb.Command {
				began := time.Now()
				answer := brain.Decide(ctx, turn)
				took := time.Since(began)
				s := &spent[i]
				s.turns, s.total, s.longest = s.turns+1, s.total+took, max(s.longest, took)
				s.all = append(s.all, took)
				return answer
			})
		})}
	}
	a := fight(t, 6, config...)
	for i, nation := range seats {
		n, _ := a.State().World.Content().Nations.Get(nation)
		for at, p := range n.Provinces {
			if at < 8 {
				a.put(nation, string(p), []string{"pikemen", "archers", "light_horse"}[(i+at)%3], 2)
			}
		}
	}
	for i := 0; i < 8; i += 2 {
		a.war(seats[i], seats[i+1])
	}
	run(t, a.Trial, 3*hour/2)
	var table strings.Builder
	for i, s := range spent {
		slices.Sort(s.all)
		o := a.Orders(kernel.Seat(i + 1)) //nolint:gosec // At most 16.
		_, _ = fmt.Fprintf(&table, "\n| %s | %v | %v | %v | %d | %d (%d, %d) |", seats[i], s.total/time.Duration(s.turns),
			s.all[len(s.all)*99/100], s.longest, len(a.army(seats[i])), o.Given, o.Refused, o.Most)
	}
	progress("decisions of 16 insane bots, the first 8 at war\n| Nation | Average | p99 | Longest | Units | Commands (refused, most) |\n"+
		"| --- | --- | --- | --- | --- | --- |%s\n%v", table.String(), &r)
}
