package state

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func landScope() *pb.UnitScope {
	return &pb.UnitScope{Units: &pb.UnitScope_Branch{Branch: pb.UnitBranch_UNIT_BRANCH_LAND}}
}

func seaScope() *pb.UnitScope {
	return &pb.UnitScope{Units: &pb.UnitScope_Branch{Branch: pb.UnitBranch_UNIT_BRANCH_SEA}}
}

func provinceScope(key string) *pb.UnitScope {
	return &pb.UnitScope{Units: &pb.UnitScope_Province{Province: key}}
}

func fallBackKind(scope *pb.UnitScope, percent uint32) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_FallBack{FallBack: &pb.FallBackRule{Scope: scope, StrengthPercent: percent}}}
}

func stanceKind(scope *pb.UnitScope, stance pb.Stance) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_Stance{Stance: &pb.StanceRule{Scope: scope, Stance: stance}}}
}

func recruitKind(province, unit string, count uint32) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_Recruit{Recruit: &pb.RecruitRule{
		Place: &pb.RecruitRule_Province{Province: province}, Unit: unit, Count: count,
	}}}
}

func bordersKind(unit string, count uint32) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_Recruit{Recruit: &pb.RecruitRule{
		Place: &pb.RecruitRule_Borders{Borders: true}, Unit: unit, Count: count,
	}}}
}

// The attackers are strong enough to hurt the army, and too weak to destroy it.
const attackers, defenders = 5, 5

// retreat is a match in which England, in seat 1, is at war with France, in seat 2, and has an army next to the French
// one at the town of front.
type retreat struct {
	*testing.T
	*Match
	england, france world.NationID
	front           world.Province
	base            world.Hex // The town of front.
	army            []world.UnitID
}

// newRetreat picks a front from which at least three other French towns can be reached. Edit changes the match before
// the armies come.
func newRetreat(t *testing.T, edit func(r *retreat)) *retreat {
	t.Helper()
	r := &retreat{T: t, Match: newDuel(t)}
	r.england, r.france = nationAt(t, r.Match, 1), nationAt(t, r.Match, 2)
	for seat := range kernel.Seat(3) {
		setMoney(t, r.Match, nationAt(t, r.Match, seat+1), 100_000_000)
	}
	capital := capitalOf(t, r.Match, r.france)
	for p := range r.State().World.Provinces() {
		if p.Owner == r.france && p.ID != capital.ID {
			r.front, r.base = p, townAt(t, r.Match, p.ID)
			if len(r.ways(r.france)) >= 3 {
				break
			}
		}
	}
	if edit != nil {
		edit(r)
	}
	w := r.State().World
	for range defenders {
		id, err := w.AddUnit(r.france, "pikemen", r.base)
		if err != nil {
			t.Fatal(err)
		}
		r.army = append(r.army, id)
	}
	addUnits(t, r.Match, r.england, "pikemen", r.beside(r.base), attackers)
	reattach(t, r.Match)
	declare(t, r.Match, 1, 2)
	return r
}

// beside returns land next to a hex.
func (r *retreat) beside(h world.Hex) world.Hex {
	r.Helper()
	for _, n := range h.Neighbours() {
		if !r.State().World.Tile(n).Terrain.IsSea() {
			return n
		}
	}
	r.Fatalf("no land beside %v", h)
	return world.Hex{}
}

// ways returns the provinces of a nation other than the front whose towns can be reached from it without coming next
// to one of the enemies, nearest first.
func (r *retreat) ways(owner world.NationID, enemies ...world.Hex) []world.ProvinceID {
	r.Helper()
	w := r.State().World
	costs, _, err := military.TerrainCosts(w.Content())
	if err != nil {
		r.Fatal(err)
	}
	open := func(h world.Hex) (world.Terrain, bool) {
		return w.Tile(h).Terrain, !slices.ContainsFunc(enemies, func(e world.Hex) bool { return e.Distance(h) <= 1 })
	}
	var finder world.Pathfinder
	cost := map[world.ProvinceID]int64{}
	var list []world.ProvinceID
	for p := range w.Provinces() {
		if p.Sea || p.Owner != owner || p.ID == r.front.ID {
			continue
		}
		if path, err := finder.Find(r.base, townAt(r.T, r.Match, p.ID), open, &costs); err == nil {
			cost[p.ID], list = path.Cost, append(list, p.ID)
		}
	}
	slices.SortStableFunc(list, func(a, b world.ProvinceID) int { return int(cost[a] - cost[b]) })
	return list
}

func (r *retreat) step(last kernel.Tick) {
	r.Helper()
	steps(r.T, r.Match, last)
}

// attacked has England attack until the army has an order, and then stay where it is.
func (r *retreat) attacked() {
	r.Helper()
	enemies, own := unitIDs(r.T, r.Match, 1, "france"), unitIDs(r.T, r.Match, 1, "england")
	if len(enemies) == 0 || len(own) != attackers {
		r.Fatalf("England has %d units and sees %d", len(own), len(enemies))
	}
	// Not mustAccept, because the IDs of its commands differ between two matches that are compared.
	sendAll(r.T, r.Match, 1, attackCommand(enemies[0], own...))
	r.until("the army falls back", func() bool { return r.leaves() })
	sendAll(r.T, r.Match, 1, stopCommand(own...)) // Those that flee do not obey.
	r.step(r.Tick() + 1)
}

func (r *retreat) until(what string, so func() bool) {
	r.Helper()
	for last := r.Tick() + 3*hour; !so(); {
		if r.Tick() >= last {
			r.Fatalf("never: %s", what)
		}
		r.step(r.Tick() + 1)
	}
}

// leaves reports whether a unit of the army has a plain order to move.
func (r *retreat) leaves() bool {
	for o := range r.State().Military.Orders() {
		if o.Kind == world.OrderMove && slices.Contains(r.army, o.Unit) {
			return true
		}
	}
	return false
}

// at reports whether all that is left of the army is on a hex. Those that leave may still lose a unit while the enemy
// strikes them on their way out.
func (r *retreat) at(h world.Hex) bool {
	r.Helper()
	left := 0
	for _, id := range r.army {
		if u, ok := r.State().World.Unit(id); !ok {
			continue
		} else if u.Hex != h {
			return false
		}
		left++
	}
	if left < defenders/2 {
		r.Fatalf("only %d units are left", left)
	}
	return true
}

func (r *retreat) outcome(rule int) pb.RuleOutcome {
	r.Helper()
	return standingOf(r.T, r.Match, 2).GetRules()[rule].GetOutcome()
}

// This is the check of task P7-03: the player puts a rule and is never heard from again. An enemy attacks, and the
// army withdraws to the nearest town that is safe, which is not the nearest one. It goes the same whether or not
// anybody is connected, and in a match that was saved on the way.
func TestAttackedArmyWithdraws(t *testing.T) {
	t.Parallel()
	var goals []world.Hex
	build := func() *retreat {
		var enemy world.Hex
		r := newRetreat(t, func(r *retreat) {
			enemy = r.beside(townAt(t, r.Match, r.ways(r.france)[0]))
			addUnits(t, r.Match, nationAt(t, r.Match, 3), "pikemen", enemy, 1)
			declare(t, r.Match, 3, 2)
		})
		nearest, safe := r.ways(r.france)[0], r.ways(r.france, enemy)
		if slices.Contains(safe, nearest) || len(safe) == 0 {
			t.Fatal("no town to choose from")
		}
		goals = append(goals, townAt(t, r.Match, safe[0]))
		sendAll(t, r.Match, 2, putCommand(0, fallBackKind(landScope(), 90)))
		r.attacked()
		return r
	}
	alone, watched := build(), build()
	goal := goals[0]
	if got := alone.outcome(0); got != done {
		t.Fatalf("outcome %v", got)
	}
	feed, ok := watched.Feed(2)
	if !ok {
		t.Fatal("no feed")
	}
	restored, err := Restore(snapshot(t, alone.Match), realContent())
	if err != nil {
		t.Fatal(err)
	}
	alone.until("the army is in the nearest safe town", func() bool {
		watched.step(alone.Tick())
		feed.Next()
		return alone.at(goal)
	})
	last := alone.Tick() + 10*300
	alone.step(last)
	if !alone.at(goal) {
		t.Error("the army left the town again")
	}
	if got := alone.outcome(0); got != pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO {
		t.Errorf("outcome %v", got)
	}
	watched.step(last)
	steps(t, restored, last)
	want := hash(t, alone.Match)
	if hash(t, watched.Match) != want {
		t.Error("the match with a player connected went differently")
	}
	if hash(t, restored) != want {
		t.Error("the restored match went differently")
	}
}

func TestAttackedArmyWithdrawsToAnAlly(t *testing.T) {
	t.Parallel()
	var ally world.ProvinceID
	r := newRetreat(t, func(r *retreat) {
		ally = r.ways(r.france)[0]
		if err := r.State().World.SetOwner(ally, nationAt(t, r.Match, 3)); err != nil {
			t.Fatal(err)
		}
		sign(t, r.Match, 2, 3, pactTerm(diplomacy.PactAlliance))
	})
	mustAccept(t, r.Match, 2, putCommand(0, fallBackKind(provinceScope(r.front.Key), 90)))
	r.attacked()
	r.until("the army is in the town of its ally", func() bool { return r.at(townAt(t, r.Match, ally)) })
}

// With no town to go to the army holds, and the rule says so.
func TestAttackedArmyWithoutATownHolds(t *testing.T) {
	t.Parallel()
	r := newRetreat(t, func(r *retreat) {
		w := r.State().World
		for p := range w.Provinces() {
			if p.Owner == r.france && p.ID != r.front.ID {
				if err := w.SetOwner(p.ID, r.england); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	mustAccept(t, r.Match, 2, putCommand(0, fallBackKind(landScope(), 90)))
	mustAccept(t, r.Match, 1, attackCommand(unitIDs(t, r.Match, 1, "france")[0], unitIDs(t, r.Match, 1, "england")...))
	r.until("the rule finds no refuge", func() bool { return r.outcome(0) == pb.RuleOutcome_RULE_OUTCOME_NO_REFUGE })
	if r.leaves() || !r.at(r.base) {
		t.Error("the army does not hold")
	}
}

// An army that its player moves is left alone, also under attack. One that no rule or a rule of 0 percent is about
// stays.
func TestPlayerBringsTheArmyBack(t *testing.T) {
	t.Parallel()
	r := newRetreat(t, nil)
	mustAccept(t, r.Match, 2, putCommand(0, fallBackKind(landScope(), 90)))
	r.attacked()
	r.until("it has left", func() bool { return !r.at(r.base) })
	view, _ := r.View(2)
	var own []uint64
	for _, u := range view.GetUnits() {
		if u.GetOwner() == "france" && !u.GetRouted() {
			own = append(own, u.GetId())
		}
	}
	mustAccept(t, r.Match, 2, marchCommand(r.base, own...))
	r.until("it is back", func() bool {
		back := 0
		for u := range r.State().World.Units() {
			if u.Owner == r.france && u.Hex == r.base {
				back++
			}
		}
		return back == len(own)
	})

	stay := newRetreat(t, nil)
	mustAccept(t, stay.Match, 2, putCommand(0, fallBackKind(provinceScope(stay.front.Key), 0)), putCommand(0, fallBackKind(landScope(), 90)))
	mustAccept(t, stay.Match, 1, attackCommand(unitIDs(t, stay.Match, 1, "france")[0], unitIDs(t, stay.Match, 1, "england")...))
	stay.until("the army is badly hurt", func() bool {
		u, ok := stay.State().World.Unit(stay.army[0])
		return !ok || u.Strength < u.FullStrength*7/10 || !stay.State().Military.Obeys(u.ID)
	})
	if stay.leaves() {
		t.Error("the garrison left")
	}
}

func TestStanceRuleInAMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	capital := capitalOf(t, m, england)
	addUnits(t, m, england, "pikemen", townAt(t, m, capital.ID), 2)
	reattach(t, m)
	units := unitIDs(t, m, 1, "england")
	stances := func() (list []pb.Stance) {
		view, _ := m.View(1)
		for _, u := range view.GetUnits() {
			if slices.Contains(units, u.GetId()) {
				list = append(list, u.GetStance())
			}
		}
		return list
	}
	hold, bold := pb.Stance_STANCE_HOLD, pb.Stance_STANCE_AGGRESSIVE
	mustAccept(t, m, 1, putCommand(0, stanceKind(provinceScope(capital.Key), hold)), putCommand(0, stanceKind(landScope(), bold)),
		putCommand(0, stanceKind(seaScope(), bold)))
	nextEconomyTick(t, m)
	if got := stances(); !slices.Equal(got, []pb.Stance{hold, hold}) {
		t.Fatalf("stances %v", got)
	}
	var outcomes []pb.RuleOutcome
	for _, r := range standingOf(t, m, 1).GetRules() {
		outcomes = append(outcomes, r.GetOutcome())
	}
	if want := []pb.RuleOutcome{done, pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO, pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO}; !slices.Equal(outcomes, want) {
		t.Errorf("outcomes %v, want %v", outcomes, want)
	}
	// It overrides the player, until it is off.
	mustAccept(t, m, 1, stanceCommand(bold, units...))
	nextEconomyTick(t, m)
	if got := stances(); !slices.Equal(got, []pb.Stance{hold, hold}) {
		t.Errorf("stances %v", got)
	}
	mustAccept(t, m, 1, turnedOff(putCommand(1, stanceKind(provinceScope(capital.Key), hold))))
	nextEconomyTick(t, m)
	if got := stances(); !slices.Equal(got, []pb.Stance{bold, bold}) {
		t.Errorf("stances %v", got)
	}
}

func TestRecruitRuleInAMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	capital := capitalOf(t, m, england)
	s := m.State()
	setMoney(t, m, england, 1_000_000)
	drain(t, m, england, "arms")
	give(t, m, england, "arms", 5000)
	outcome := func() pb.RuleOutcome { return standingOf(t, m, 1).GetRules()[0].GetOutcome() }
	pikemen := func() (n int) {
		for u := range s.World.Units() {
			if u.Owner == england && u.Type == "pikemen" {
				n++
			}
		}
		return n
	}
	// With 5 arms and a reserve of 3, it can order two.
	mustAccept(t, m, 1, reserveCommand("arms", 3000), putCommand(0, recruitKind(capital.Key, "pikemen", 3)))
	nextEconomyTick(t, m)
	if n := len(s.Military.Queue(capital.ID)); n != 2 || outcome() != done || stockOf(m, england, "arms") != 4000 {
		t.Fatalf("%d in the queue, outcome %v, %d arms", n, outcome(), stockOf(m, england, "arms"))
	}
	// A reserve that is raised later binds the one that waits, also when its turn comes.
	mustAccept(t, m, 1, reserveCommand("arms", 4000))
	for range 17 {
		nextEconomyTick(t, m)
	}
	if pikemen() != 1 || stockOf(m, england, "arms") != 4000 || outcome() != pb.RuleOutcome_RULE_OUTCOME_RESERVE {
		t.Fatalf("%d pikemen, %d arms, outcome %v", pikemen(), stockOf(m, england, "arms"), outcome())
	}
	// One that the player orders itself takes from it.
	mustAccept(t, m, 1, reserveCommand("arms", 0))
	for range 34 {
		nextEconomyTick(t, m)
	}
	if pikemen() != 3 || outcome() != pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO || stockOf(m, england, "arms") != 2000 {
		t.Fatalf("%d pikemen, %d arms, outcome %v", pikemen(), stockOf(m, england, "arms"), outcome())
	}
	// A unit that has marched away is replaced.
	for u := range s.World.Units() {
		if u.Owner == england && u.Type == "pikemen" {
			away := slices.Collect(s.World.Provinces())
			at := slices.IndexFunc(away, func(p world.Province) bool { return p.Owner == england && p.ID != capital.ID })
			if err := s.World.MoveUnit(u.ID, townAt(t, m, away[at].ID)); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	nextEconomyTick(t, m)
	if n := len(s.Military.Queue(capital.ID)); n != 1 || outcome() != done {
		t.Errorf("%d in the queue, outcome %v", n, outcome())
	}
}

func TestRecruitAtBordersInAMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	s := m.State()
	give(t, m, france, "arms", 100_000)
	setMoney(t, m, france, 100_000_000)
	borders := func() []world.ProvinceID { return s.Military.Borders(s.World, s.sight(), france) }
	before := borders()
	// England takes a province in the middle of France, so that there is a border whoever else plays.
	r := &retreat{T: t, Match: m, france: france, front: capitalOf(t, m, france)}
	r.base = townAt(t, m, r.front.ID)
	if err := s.World.SetOwner(r.ways(france)[0], england); err != nil {
		t.Fatal(err)
	}
	reattach(t, m)
	list := borders()
	if len(list) == 0 || slices.Equal(list, before) {
		t.Fatalf("borders %v, before %v", list, before)
	}
	mustAccept(t, m, 2, putCommand(0, bordersKind("pikemen", 1)))
	nextEconomyTick(t, m)
	for p := range s.World.Provinces() {
		if p.Owner != france {
			continue
		}
		if n := len(s.Military.Queue(p.ID)); n != 0 && !slices.Contains(list, p.ID) || n > 1 {
			t.Errorf("%d recruits in %s", n, p.Key)
		}
	}
	if !slices.ContainsFunc(list, func(id world.ProvinceID) bool { return len(s.Military.Queue(id)) == 1 }) {
		t.Errorf("no recruits at the borders, outcome %v", standingOf(t, m, 2).GetRules()[0].GetOutcome())
	}
}

// Whatever three nations with rules about units do, the rules leave every reserve, nothing is made or lost, and a
// saved match goes on in the same way.
func TestMilitaryRulesKeepReserves(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s, rng := m.State(), rand.New(rand.NewPCG(5, 6)) //nolint:gosec // A repeatable test.
	units := []string{"pikemen", "archers", "lancers", "galleys"}
	for round := range 25 {
		for seat := range kernel.Seat(3) {
			seat++
			nation := nationAt(t, m, seat)
			for _, good := range []economy.Asset{"arms", "lumber", "horses"} {
				give(t, m, nation, good, kernel.Quantity(1+rng.IntN(4000)))
			}
			give(t, m, nation, economy.Money, kernel.Quantity(1+rng.IntN(400_000)))
			commands := []*pb.Command{reserveCommand("", rng.Int64N(1_500_000)), reserveCommand("arms", rng.Int64N(12_000))}
			if round < 5 {
				commands = append(commands, putCommand(0, recruitKind(capitalOf(t, m, nation).Key, units[rng.IntN(4)], 1+rng.Uint32N(9))),
					putCommand(0, bordersKind(units[rng.IntN(4)], 1+rng.Uint32N(3))), putCommand(0, buyKind("arms", 1+rng.Int64N(4), 5000, 30)))
			}
			mustAccept(t, m, seat, commands...)
		}
		at := (m.Tick()/300 + 1) * 300
		steps(t, m, at-1)
		held := map[world.NationID]map[economy.Asset]kernel.Quantity{}
		for n := range s.World.Nations() {
			held[n.ID] = map[economy.Asset]kernel.Quantity{}
			for a, q := range s.Ledger.Balances(economy.NationAccount(n.ID)) {
				held[n.ID][a] = q
			}
		}
		if err := runStanding(s, at, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.Ledger.Check(); err != nil {
			t.Fatal(err)
		}
		for n, before := range held {
			for a, q := range before {
				if now := stockOf(m, n, a); now < min(q, s.Standing.Reserve(n, a)) {
					t.Fatalf("tick %d: %s of nation %d fell from %d to %d", at, a, n, q, now)
				}
			}
		}
		// What the military takes for the entries that rules ordered leaves the reserves too.
		before := map[world.NationID]kernel.Quantity{}
		for n := range s.World.Nations() {
			before[n.ID] = stockOf(m, n.ID, "arms")
		}
		steps(t, m, at)
		for n, q := range before {
			if now := stockOf(m, n, "arms"); now < min(q, s.Standing.Reserve(n, "arms")) {
				t.Fatalf("tick %d: arms of nation %d fell from %d to %d", at, n, q, now)
			}
		}
	}
	if len(slices.Collect(s.World.Units())) == 0 {
		t.Error("nobody was recruited")
	}
	saved, err := Restore(snapshot(t, m), realContent())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Match{m, saved} {
		nextEconomyTick(t, x)
		nextEconomyTick(t, x)
	}
	if hash(t, m) != hash(t, saved) || !proto.Equal(standingOf(t, m, 1), standingOf(t, saved, 1)) {
		t.Error("the restored match went differently")
	}
}

func TestRuleCommandsForUnits(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	own, foreign := capitalOf(t, m, nationAt(t, m, 1)).Key, capitalOf(t, m, nationAt(t, m, 2)).Key
	sea := ""
	for p := range m.State().World.Provinces() {
		if p.Sea {
			sea = p.Key
		}
	}
	hold := pb.Stance_STANCE_HOLD
	notBorders := bordersKind("pikemen", 1)
	notBorders.GetRecruit().Place = &pb.RecruitRule_Borders{}
	for want, rules := range map[kernel.Result][]*pb.PutRule{
		kernel.Accepted: {
			recruitKind(own, "pikemen", 1), recruitKind(own, "galleys", 100), bordersKind("pikemen", 5),
			stanceKind(landScope(), hold), stanceKind(provinceScope(foreign), hold), stanceKind(provinceScope(sea), hold),
			fallBackKind(seaScope(), 0), fallBackKind(provinceScope(foreign), 90),
		},
		kernel.InvalidTarget: {
			recruitKind(foreign, "pikemen", 1), recruitKind(sea, "pikemen", 1), recruitKind("atlantis", "pikemen", 1),
			stanceKind(provinceScope("atlantis"), hold), fallBackKind(provinceScope("atlantis"), 5),
		},
		kernel.Malformed: {
			recruitKind("", "pikemen", 1), recruitKind(own, "", 1), recruitKind(own, "knights", 1),
			recruitKind(own, "pikemen", 0), recruitKind(own, "pikemen", 101), recruitKind(own, "pikemen", math.MaxUint32),
			notBorders, bordersKind("knights", 1),
			stanceKind(nil, hold), stanceKind(&pb.UnitScope{}, hold), stanceKind(provinceScope(""), hold),
			stanceKind(landScope(), pb.Stance_STANCE_UNSPECIFIED), stanceKind(landScope(), 99),
			fallBackKind(landScope(), 91), fallBackKind(landScope(), 256), fallBackKind(nil, 50),
			fallBackKind(&pb.UnitScope{Units: &pb.UnitScope_Branch{Branch: 9}}, 50),
			{Kind: &pb.PutRule_Recruit{}},
			{Kind: &pb.PutRule_Stance{}},
			{Kind: &pb.PutRule_FallBack{}},
		},
	} {
		for _, rule := range rules {
			if got := submitAll(t, m, 1, putCommand(0, rule)); got[0] != want {
				t.Errorf("%v: result %v, want %v", rule, got[0], want)
			}
		}
	}
	list := standingOf(t, m, 1).GetRules()
	if len(list) != 8 {
		t.Fatalf("%d rules", len(list))
	}
	for i, want := range []proto.Message{
		recruitKind(own, "pikemen", 1).GetRecruit(), recruitKind(own, "galleys", 100).GetRecruit(), bordersKind("pikemen", 5).GetRecruit(),
	} {
		if !proto.Equal(list[i].GetRecruit(), want) {
			t.Errorf("rule %v, want %v", list[i], want)
		}
	}
	if !proto.Equal(list[5].GetStance(), stanceKind(provinceScope(sea), hold).GetStance()) ||
		!proto.Equal(list[7].GetFallBack(), fallBackKind(provinceScope(foreign), 90).GetFallBack()) {
		t.Errorf("rules %v", list)
	}
}
