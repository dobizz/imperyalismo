package planner

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// ticksPerMinute is the length of an economy tick, in which the economy changes.
const ticksPerMinute = 300

// nation is the summary of a view that all parts of the planner work on. It is made once for each decision,
// and what they order is added to it, so that a later part knows of it.
//
// "Soon" means once everything that is ordered is built.
type nation struct {
	rules  *rules
	view   *pb.ViewSnapshot
	minute int64

	money, debt int64
	stage       pb.SolvencyStage
	// income is what taxes and coins brought in the last minute, and upkeep what went out for good.
	income, upkeep int64
	stock          map[string]int64

	people int64
	// eaten is the food that people and soldiers need in a minute.
	eaten int64
	// foodNow is the food that is made in a minute, and foodSoon what it will be with enough workers.
	foodNow, foodSoon int64
	hungry            bool
	// flow is what the stock of a good will gain in a minute soon, if all workshops get all that they need.
	flow map[string]int64
	// starved holds the input that keeps the makers of a good from working, by good.
	starved map[string]string
	// best is the most that a building has made of a good, which knows about technologies.
	best map[string]int64

	load, capacity int64 // Capacity is that of soon.
	free           int   // Building slots.
	land, sea      int64 // Transport that is left soon.
	provinces      []*province
}

// province is one that the nation can use.
type province struct {
	key    string
	view   *pb.ProvinceEconomy
	people int64
	spare  int64 // Labour that is left soon, or below 0 if there is too little.
	// farming is the labour that is left soon for making food, which goes before all other work.
	farming int64
	free    int
	idle    bool // Nothing is in the queue.
	drafted bool // A unit was ordered in this decision.
	linked  bool
	roads   int
	ports   int
	choices map[string][]string // What can be built, with the goods to extract.
}

func (p *province) can(key, good string) bool {
	goods, ok := p.choices[key]
	return ok && (good == "" || slices.Contains(goods, good))
}

func (r *rules) summarise(view *pb.ViewSnapshot) *nation {
	e := view.GetEconomy()
	n := &nation{
		rules: r, view: view, minute: int64(view.GetTick()) / ticksPerMinute,
		money: e.GetFinances().GetMoney(), debt: e.GetFinances().GetDebt(), stage: e.GetFinances().GetStage(),
		stock: map[string]int64{}, flow: map[string]int64{}, starved: map[string]string{}, best: map[string]int64{},
		load: int64(e.GetGovernance().GetLoad()), capacity: int64(e.GetGovernance().GetCapacity()),
		land: e.GetTransport().GetLand() - e.GetTransport().GetLandUsed(),
		sea:  e.GetTransport().GetSea() - e.GetTransport().GetSeaUsed(),
	}
	for _, s := range e.GetStock() {
		n.stock[s.GetGood()] = s.GetAmount()
	}
	for _, f := range e.GetFlows() {
		switch f.GetReason() {
		case pb.FlowReason_FLOW_REASON_TAXATION, pb.FlowReason_FLOW_REASON_COINAGE:
			n.income += f.GetGained()
		case pb.FlowReason_FLOW_REASON_UPKEEP, pb.FlowReason_FLOW_REASON_INTEREST:
			n.upkeep += f.GetLost()
		case pb.FlowReason_FLOW_REASON_MILITARY_STOCK:
			if r.food[f.GetGood()] {
				n.eaten += f.GetLost()
			}
			n.flow[f.GetGood()] -= f.GetLost()
		case pb.FlowReason_FLOW_REASON_CONSUMPTION:
			n.flow[f.GetGood()] -= f.GetLost()
		}
	}
	occupied := map[string]bool{}
	for _, o := range view.GetOccupations() {
		occupied[o.GetProvince()] = !o.GetOccupying()
	}
	for _, p := range e.GetProvinces() {
		if occupied[p.GetProvince()] {
			continue
		}
		n.addProvince(p)
	}
	n.eaten += n.people * r.eats / unit
	return n
}

func (n *nation) addProvince(view *pb.ProvinceEconomy) {
	p := &province{
		key: view.GetProvince(), view: view, people: view.GetLaborers() + view.GetArtisans() + view.GetMasters(),
		spare: view.GetLabour(), farming: view.GetLabour(), free: int(view.GetFreeSlots()), idle: len(view.GetQueue()) == 0,
		linked:  view.GetConnection() != pb.Connection_CONNECTION_NO_LINK && view.GetConnection() != pb.Connection_CONNECTION_BLOCKADED,
		choices: map[string][]string{},
	}
	for _, c := range view.GetCanBuild() {
		p.choices[c.GetBuilding()] = c.GetGoods()
	}
	n.provinces = append(n.provinces, p)
	n.people += p.people
	n.free += p.free
	n.hungry = n.hungry || view.GetHunger() > pb.HungerStage_HUNGER_STAGE_FED
	for _, b := range view.GetBuildings() {
		n.addBuilding(p, b)
	}
	for _, q := range view.GetQueue() {
		n.expect(p, n.rules.byKey[q.GetBuilding()], q.GetGood())
	}
}

// addBuilding counts what a finished building does, as the server says.
func (n *nation) addBuilding(p *province, b *pb.Building) {
	kind := n.rules.byKey[b.GetBuilding()]
	if kind == nil {
		return
	}
	switch kind.role {
	case content.RoleRoad:
		p.roads++
	case content.RolePort:
		p.ports++
	}
	if b.GetLimit() == pb.BuildingLimit_BUILDING_LIMIT_NEW {
		n.expectWork(p, kind, b.GetGood())
		return
	}
	share := int64(b.GetShare())
	for _, m := range b.GetMade() {
		n.flow[m.GetGood()] += m.GetAmount()
		full := m.GetAmount() * unit / max(share, 1)
		if share == unit {
			n.best[m.GetGood()] = max(n.best[m.GetGood()], full)
		}
		if n.rules.food[m.GetGood()] {
			n.foodNow += m.GetAmount()
			n.foodSoon += full
		}
	}
	w, ok := n.running(kind, b)
	if !ok {
		return
	}
	n.employ(p, w)
	if b.GetLimit() == pb.BuildingLimit_BUILDING_LIMIT_INPUT {
		n.starved[w.outputs[0].good] = b.GetLacking()
	}
}

// running returns the work that a building does.
func (n *nation) running(kind *building, b *pb.Building) (work, bool) {
	if made := b.GetMade(); len(made) > 0 && !kind.extracts {
		// Which recipe it was shows only in what it makes, which several recipes may have in common. Then the
		// one whose inputs the nation has is the likely one.
		return n.likely(kind, made[0].GetGood())
	}
	return kind.does(b.GetGood())
}

// likely returns the recipe for a good whose scarcest input the nation has most of, as far as it is known.
func (n *nation) likely(kind *building, good string) (best work, ok bool) {
	most := int64(-1)
	for _, w := range kind.works {
		if w.outputs[0].good != good {
			continue
		}
		least := int64(unit)
		for _, in := range w.inputs {
			least = min(least, n.stock[in.good]*unit/in.amount)
		}
		if least > most {
			best, ok, most = w, true, least
		}
	}
	return best, ok
}

// expect counts a building that is ordered.
func (n *nation) expect(p *province, kind *building, good string) {
	if kind == nil {
		return
	}
	switch kind.role {
	case content.RoleGovernor:
		n.capacity += n.rules.seatCapacity
	case content.RoleRoad:
		p.roads++
	case content.RolePort:
		p.ports++
	}
	n.expectWork(p, kind, good)
}

func (n *nation) expectWork(p *province, kind *building, good string) {
	w, ok := kind.does(good)
	if ok && !kind.extracts {
		w, ok = n.likely(kind, w.outputs[0].good)
	}
	if !ok {
		return
	}
	hands := min(max(p.farming, 0), w.labour)
	n.employ(p, w)
	for _, out := range w.outputs {
		made := max(n.best[out.good], out.amount)
		n.flow[out.good] += made
		if n.rules.food[out.good] {
			n.foodSoon += made
			n.foodNow += made * hands / w.labour
		}
		switch p.view.GetConnection() {
		case pb.Connection_CONNECTION_LAND:
			n.land -= made
		case pb.Connection_CONNECTION_SEA:
			n.sea -= made
		}
	}
}

// employ takes the labour and the inputs of a work.
func (n *nation) employ(p *province, w work) {
	p.spare -= w.labour
	if n.rules.food[w.outputs[0].good] {
		p.farming -= w.labour
	}
	for _, in := range w.inputs {
		n.flow[in.good] -= in.amount
	}
}

// loadSoon is the administrative load once the people have grown until they eat all the food that is made.
func (n *nation) loadSoon() int64 { return n.load + max(0, n.foodSoon-n.eaten)/n.rules.eats }

// makes returns what a new building would make of a good in a minute.
func (n *nation) makes(w work) int64 { return max(n.best[w.outputs[0].good], w.outputs[0].amount) }

// net is what is left of the income in a minute.
func (n *nation) net() int64 { return n.income - n.upkeep }

// seatsHeld is how many slots only governor's seats may take, so that growth never leaves the nation without
// a way to govern itself.
func (n *nation) seatsHeld() int { return max(1, len(n.provinces)/4) }

// grown reports whether the land of the nation is nearly full of buildings, so that it cannot grow much by building more.
func (n *nation) grown() bool { return n.free <= 2*n.seatsHeld() }

// luxuries returns what the stock of luxuries gains in a minute soon, and how much there is.
func (n *nation) luxuries() (flow, stock int64) {
	for _, good := range n.rules.goods {
		if n.rules.luxury[good] {
			flow += n.flow[good]
			stock += n.stock[good]
		}
	}
	return flow, stock
}
