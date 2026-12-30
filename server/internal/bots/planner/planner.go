// Package planner plays a nation. The economy comes first: food first, then solvency, materials, administrative
// capacity and connections, and growth with what is left. See "Bots" in docs/design/architecture.md.
//
// Every decision makes one summary of the view, which the parts of the planner go through in the order of
// their priority with one budget. Each part looks only at that, so nothing important is lost with the memory.
//
// Units get their orders from a second summary, the front, at every turn and not only once a minute: defence first,
// then one attack, and home for whoever has nothing to do.
package planner

import (
	"context"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// mostOrders is the most commands of one decision. The driver takes 50, and what is left out comes a minute
// later.
const mostOrders = 40

// mostCommands is the most of all commands of one decision, those to units included.
const mostCommands = 50

// Planner is a brain that runs a nation.
type Planner struct {
	rules   *rules
	mandate mandate
	memory  memory
}

// New starts a planner with an empty memory, which plays with the leaning of its nation. It is a [bots.New].
func New(game bots.Game) bots.Brain {
	level, _ := bots.LevelFor(game.Content, game.Level, game.Nation) // Whoever starts a match has looked at the error.
	return start(game, level)
}

// Neutral is like New, but plays without the leaning of its nation: for comparisons, and for whoever only looks after the
// nation of a person.
func Neutral(game bots.Game) bots.Brain {
	level, _ := bots.LevelOf(game.Content, game.Level)
	return start(game, level)
}

// Uncontrolled starts a planner for the balance suite, which measures that growth without control does not pay. It plays like
// the level of the game, but goes to war for land as soon as it is only a little stronger, recruits a quarter of the people for that,
// courts all minor nations that it can pay, and builds farms without end and no governor's seats. Nobody meets it in a match. More
// wars or a smaller advantage give it less land and not more, because its armies perish.
func Uncontrolled(game bots.Game) bots.Brain {
	level, _ := bots.LevelOf(game.Content, game.Level)
	level.WarCause, level.WarName, level.WarChest, level.WarOdds = 0, 0, 0, 120
	level.Fronts, level.Courts = 5, 10
	level.ArmyPeace, level.ArmyCause, level.ArmyFull = 25, 25, 25
	p := start(game, level)
	p.mandate.overreach = true
	return p
}

func start(game bots.Game, level bots.Level) *Planner {
	return &Planner{rules: newRules(game.Content, level), mandate: fullMandate, memory: newMemory(game.Seed)}
}

// parts are what a decision goes through, the most important first.
var parts = []func(*plan){
	(*plan).tidy,
	(*plan).feed,
	(*plan).staySolvent,
	(*plan).answerEvents,
	(*plan).negotiate,
	(*plan).arm,
	(*plan).supply,
	(*plan).administer,
	(*plan).connect,
	(*plan).grow,
	(*plan).research,
	(*plan).garrison,
	(*plan).spy,
	(*plan).trade,
}

// Decide implements [bots.Brain]. The economy moves once a minute, so what it needs is decided once for each. Diplomacy
// has a round a minute too, at a moment of its own. Units get their orders in every turn, but at peace also only once a
// minute.
func (p *Planner) Decide(ctx context.Context, turn bots.Turn) []*pb.Command {
	minute := int64(turn.View.GetTick()) / ticksPerMinute
	p.memory.learn(turn.Results, minute)
	fresh, talk := minute != p.memory.minute, p.memory.due(int64(turn.View.GetTick()))
	f := newFront(p.rules, &p.memory, turn.View, mostCommands)
	f.mandate = p.mandate
	var commands []*pb.Command
	if p.mandate.keep {
		commands = refuse(turn.View)
		f.room -= len(commands)
	}
	if !fresh && !talk && len(f.enemies) == 0 {
		return commands
	}
	p.memory.minute = minute
	f.survey()
	// Before the first minute nobody knows what the nation makes.
	if (fresh || talk) && len(turn.View.GetEconomy().GetFlows()) > 0 {
		managed := p.manage(ctx, turn.View, f, fresh, talk)
		f.room -= len(managed)
		commands = append(commands, managed...)
	}
	if (fresh || len(f.enemies) > 0) && ctx.Err() == nil && turn.View.GetEconomy().GetFinances().GetStage() != pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT {
		f.command(fresh)
	}
	return append(commands, f.commands...)
}

// manage runs the parts of the economy, or only diplomacy if it has its round between two minutes. A nation whose land is
// all occupied has no economy, but still something to negotiate.
func (p *Planner) manage(ctx context.Context, view *pb.ViewSnapshot, f *front, economy, talk bool) []*pb.Command {
	t := newPlan(p.rules.summarise(view), &p.memory)
	if t.stage == pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT {
		return nil
	}
	t.front, t.alert, t.talk = f, f.alert(), talk
	t.frozen = t.mustSave()
	run := parts
	if p.mandate.keep {
		run = caretakerParts
		t.respect()
	}
	if economy = economy && len(t.provinces) > 0; !economy {
		run = []func(*plan){(*plan).negotiate}
	}
	defer func() {
		if economy {
			p.memory.lack(t.wanted, t.minute)
		}
	}()
	for _, part := range run {
		if ctx.Err() != nil {
			break // What is done so far is the most important.
		}
		part(t)
	}
	return t.commands
}

// plan is one decision in the making.
type plan struct {
	*nation
	budget   budget
	memory   *memory
	commands []*pb.Command
	// front is the summary for war, and alert how much of the nation it needs.
	front *front
	alert alert
	talk  bool // Diplomacy has its round.
	// frozen is set while the nation must save money. Then it orders nothing but food.
	frozen bool
	// hurry is set while the nation needs food now. Then a farm may displace other work and queues.
	hurry bool
	// wanted is what the nation lacks and cannot make, for the market.
	wanted map[string]int64
	// reserves is what a caretaker keeps because the player said so, by good, and ruled the provinces where a rule builds.
	reserves map[string]int64
	ruled    map[string]bool
}

func newPlan(n *nation, m *memory) *plan {
	t := &plan{nation: n, memory: m, wanted: map[string]int64{}, budget: budget{
		have: map[string]int64{money: n.money},
		keep: map[string]int64{money: moneyKept(n), timber: timberKept},
	}}
	for good, amount := range n.stock {
		t.budget.have[good] = amount
	}
	hourly, _ := n.commitments()
	t.budget.keep[money] += 2 * hourly // An instalment that is late costs more than it is worth.
	for _, p := range n.provinces {    // What is ordered and not paid yet will be, before anything new.
		for i, q := range p.view.GetQueue() {
			if kind := n.rules.byKey[q.GetBuilding()]; kind != nil && !q.GetPaid() && i == 0 {
				t.budget.spend(kind.cost, true)
			}
		}
		for range p.view.GetArtisanTraining().GetWorkers() {
			t.budget.spend(n.rules.artisan, true)
		}
		for i, q := range p.view.GetRecruitment() {
			if i == 0 && !q.GetPaid() {
				t.budget.spend(t.terms(q.GetUnit()), true)
			}
		}
		if s := p.view.GetSurvey(); s != nil && !s.GetFinished() && s.GetDone() == 0 {
			t.budget.spend([]amount{{money, n.rules.survey}}, true)
		}
	}
	return t
}

const (
	reserveMoney   = 100 * unit
	reserveMinutes = 60 // Of upkeep.
	timberKept     = 15 * unit
)

// moneyKept is the reserve of money: enough to pay for everything for a while without any income.
func moneyKept(n *nation) int64 { return reserveMoney + reserveMinutes*n.upkeep }

// order adds a command, unless it was refused not long ago or there are too many.
func (t *plan) order(c *pb.Command) bool {
	if len(t.commands) >= mostOrders || !t.memory.allows(orderKey(c), t.minute) {
		return false
	}
	t.commands = append(t.commands, c)
	return true
}

// tidy takes back what was ordered and cannot be paid, so that it does not hold up a province. If it is still
// the best thing to do, it comes back once there is enough.
func (t *plan) tidy() {
	for _, p := range t.provinces {
		if len(p.view.GetQueue()) == 0 {
			continue
		}
		q := p.view.GetQueue()[0]
		if !q.GetPaid() && q.GetWait() == pb.WaitReason_WAIT_REASON_RESOURCES {
			t.cancel(p, q)
		}
	}
}

func (t *plan) cancel(p *province, q *pb.Construction) {
	t.memory.pause(buildKey(p.key, q.GetBuilding(), q.GetGood()), t.minute)
	t.order(&pb.Command{Intention: &pb.Command_CancelConstruction{CancelConstruction: &pb.CancelConstruction{
		Province: p.key, Construction: q.GetId(),
	}}})
}

// step is a building that the planner could order.
type step struct {
	kind *building
	good string // What it extracts, or empty.
	at   *province
}

// site returns the best province for a building, or nil. It must have a free slot, nothing in its queue and
// at least this much labour left. In a hurry the queue does not matter, nor does other work than farming.
func (t *plan) site(kind *building, good string, labour int64) *province {
	var best *province
	for _, p := range t.provinces {
		if t.ruled[p.key] && !t.hurry {
			continue // The queue belongs to the rule.
		}
		left := p.spare
		if t.hurry {
			left = p.farming
		}
		if !p.idle && !t.hurry || p.free == 0 || !p.can(kind.key, good) || len(kind.works) > 0 && (!p.linked || left < labour) ||
			!t.memory.allows(buildKey(p.key, kind.key, good), t.minute) {
			continue
		}
		if best == nil || t.better(kind, p, best) {
			best = p
		}
	}
	return best
}

// better compares two sites. What needs workers goes to where most are free, and what needs none to where
// there is most room.
func (t *plan) better(kind *building, a, b *province) bool {
	if len(kind.works) > 0 && a.spare != b.spare {
		return a.spare > b.spare
	}
	return a.free > b.free
}

// build orders a building, or saves for it. It reports whether it was ordered.
func (t *plan) build(s step, urgent bool) bool {
	if !t.budget.spend(s.kind.cost, urgent) {
		return false
	}
	if !t.order(&pb.Command{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{
		Province: s.at.key, Building: s.kind.key, Good: s.good,
	}}}) {
		return false
	}
	t.expect(s.at, s.kind, s.good)
	s.at.idle = false
	s.at.free--
	t.free--
	return true
}

// farm returns the site for a building that makes food, and what it would make. The one that makes most is
// best.
func (t *plan) farm(labour int64) (best step, most int64) {
	for _, kind := range t.rules.buildings {
		for _, w := range kind.works {
			good := w.outputs[0].good
			if !kind.extracts || !t.rules.food[good] || t.makes(w) <= most {
				continue
			}
			if at := t.site(kind, good, min(labour, w.labour)); at != nil {
				best, most = step{kind, good, at}, t.makes(w)
			}
		}
	}
	return best, most
}

// flowSpare is what must be left of a building material when a workshop has taken its share.
const flowSpare = unit / 2

// way returns the fewest buildings that make a good flow at this rate, and the one to begin with. There is no
// way if a step has no site, or the nation would need more than depth steps after each other.
func (t *plan) way(good string, rate int64, depth int) (steps int, first step, ok bool) {
	if t.flow[good] >= rate {
		return 0, step{}, true
	}
	if depth == 0 {
		return 0, step{}, false
	}
	if lacking := t.starved[good]; lacking != "" { // Another workshop would starve too.
		return t.way(lacking, flowSpare, depth-1)
	}
	for _, kind := range t.rules.makers(good) {
		for _, w := range kind.works {
			if !slices.ContainsFunc(w.outputs, func(o amount) bool { return o.good == good }) {
				continue
			}
			target := ""
			if kind.extracts {
				target = good
			}
			at := t.site(kind, target, w.labour)
			if at == nil {
				continue
			}
			count, begin, possible := t.needs(kind, w, depth-1)
			if !possible {
				continue
			}
			if count == 0 {
				begin = step{kind, target, at}
			}
			if count++; !ok || count < steps {
				steps, first, ok = count, begin, true
			}
		}
	}
	return steps, first, ok
}

// needs is way for all inputs of a work and all goods that its building costs.
func (t *plan) needs(kind *building, w work, depth int) (steps int, first step, ok bool) {
	add := func(good string, rate int64) bool {
		count, begin, possible := t.way(good, rate, depth)
		if possible && count > 0 && steps == 0 {
			first = begin
		}
		steps += count
		return possible
	}
	for _, in := range w.inputs {
		rate := in.amount
		if t.rules.material[in.good] {
			rate += flowSpare
		}
		if !add(in.good, rate) {
			return 0, step{}, false
		}
	}
	for _, c := range kind.cost {
		if c.good != money && t.stock[c.good] < c.amount && !add(c.good, flowSpare) {
			return 0, step{}, false
		}
	}
	return steps, first, true
}

// deepest is how many buildings may have to follow each other in a [plan.way].
const deepest = 5

// ensure orders the next building on the way to a flow of a good, if there is one.
func (t *plan) ensure(good string, rate int64) {
	if steps, first, ok := t.way(good, rate, deepest); ok && steps > 0 {
		t.build(first, false)
	}
}
