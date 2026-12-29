package economy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Amount is an amount of an asset.
type Amount struct {
	Asset  Asset
	Amount kernel.Quantity
}

// Report is what a nation may know of its own economy. It is made for package vision, which decides what
// players get. It holds no internal IDs but those of its provinces.
type Report struct {
	Money, Debt kernel.Quantity
	Finances    Finances
	// BankruptAt is the tick at which the nation is bankrupt if it stays insolvent, or 0 if it is not.
	BankruptAt kernel.Tick
	Stock      []Amount // Goods in key order, leaving out those that the nation has none of.
	Flows      []Flow   // Of the last minute.
	Transport  Transport
	Governance Governance
	Provinces  []ProvinceReport
}

// ProvinceReport describes a province for its owner.
type ProvinceReport struct {
	ID     world.ProvinceID
	People People
	// Connection is how its goods get to the capital now.
	Connection Connection
	// Load is what the province adds to the administrative load of its owner.
	Load Load
	// Unrest is from 0 to 100, and UnrestPerHour how it moves as things stand, before those limits.
	Unrest, UnrestPerHour int
	// Labour is what the people can do in the next economy tick, and LabourUsed what they did in the last.
	Labour, LabourUsed kernel.Quantity
	// LostToHunger and LostToWants are the labour that they would do besides, if they had food and luxuries.
	LostToHunger, LostToWants kernel.Quantity
	Buildings                 []BuildingReport
	Queue                     []WorkReport
	Artisans, Masters         TrainingReport
	Slots, FreeSlots          int
	// CanBuild lists what the province has a place for and the nation the technology, whether or not there is a
	// free slot.
	CanBuild []Building
	Survey   SurveyReport
	Move     MoveReport      // Of the capital to this province.
	Deposits []DepositReport // Those that the owner knows, in map order.
}

// BuildingReport describes what a building did in the last economy tick.
type BuildingReport struct {
	Building
	// New is set if the building has not worked for its owner yet. Then nothing below is set.
	New bool
	// Level is the share of its full output that it made, from 0 to 1.
	Level kernel.Quantity
	Limit Limit
	// Lacking is the input that was short, if Limit is LackOfInput.
	Lacking Asset
	// Made follows from Level and what the building can make now, so for up to a minute after the nation has
	// learned something it is what the building would have made with that.
	Made []Amount
}

// Wait is why an order is not carried out yet.
type Wait uint8

// The reasons.
const (
	NoWait            Wait = iota // Work goes on in the next economy tick.
	WaitForTurn                   // Others in the queue come first.
	WaitForGoods                  // The nation lacks a part of the cost.
	WaitForCredit                 // The nation is insolvent.
	WaitForFood                   // The people of the province are hungry.
	WaitForWorkers                // The province has nobody to train.
	WaitForLiberation             // Another nation occupies the province.
)

// WorkReport describes an entry of a construction queue.
type WorkReport struct {
	Work
	Wait    Wait
	Missing []Amount // What the nation lacks, if Wait is WaitForGoods.
}

// TrainingReport describes an order to train workers. How many still wait is in [People].
type TrainingReport struct {
	Wait    Wait // NoWait also if nothing is ordered.
	Missing []Amount
}

// Report returns the economy of a nation. It is empty if there is no such nation.
//
// It holds nothing about other nations. A province that has changed hands shows its new owner neither the
// orders of the old one nor what its buildings made for it.
func (e *Economy) Report(w *world.World, l *Ledger, id world.NationID) Report {
	return e.Reporter(w, l)(id)
}

// Reporter returns [Economy.Report] for the state as it is now. What the reports of all nations need is worked out only
// once, so use it for several nations, and before anything changes.
func (e *Economy) Reporter(w *world.World, l *Ledger) func(world.NationID) Report {
	governance, loads := e.administration(w) // It works out the links too.
	deposits := make([][]world.Deposit, len(e.provinces))
	for d := range w.Deposits() {
		at := w.Tile(d.Hex).Province - 1
		deposits[at] = append(deposits[at], d)
	}
	provinces := make([][]world.Province, len(e.nations)) // By position in Economy.nations.
	for p := range w.Provinces() {
		if at, ok := e.position(p.Owner); ok {
			provinces[at] = append(provinces[at], p)
		}
	}
	return func(id world.NationID) Report {
		at, ok := e.position(id)
		if !ok {
			return Report{}
		}
		return e.report(l, id, governance[at], provinces[at], loads, deposits)
	}
}

// report is Report with the provinces of the nation, and with the loads and deposits of all provinces, by position.
func (e *Economy) report(l *Ledger, id world.NationID, g Governance, provinces []world.Province, loads []Load, deposits [][]world.Deposit) Report {
	n := e.nation(id)
	account := NationAccount(id)
	r := Report{Money: l.Balance(account, Money), Debt: n.debt, Finances: e.Finances(l, id), Flows: l.LastFlows(id), Transport: n.transport}
	links := e.network.links
	r.Governance = g
	if n.stage() == Insolvent {
		r.BankruptAt = n.insolventSince + e.rules.balance.bankruptcy
	}
	for asset, amount := range l.Balances(account) {
		if asset != Money {
			r.Stock = append(r.Stock, Amount{asset, amount})
		}
	}
	for _, p := range provinces {
		province := e.reportProvince(l, id, p, deposits[p.ID-1])
		province.Connection, province.Load = links[p.ID-1], loads[p.ID-1]
		province.Unrest = int(e.provinces[p.ID-1].unrest)
		if rate := n.rules.balance.unrestRate(r.Governance); p.Occupier != 0 {
			province.UnrestPerHour = 0
		} else if rate > 0 {
			province.UnrestPerHour = int(rate)
		} else {
			province.UnrestPerHour = -int(min(n.rules.balance.unrestDecay, int64(province.Unrest)))
		}
		r.Provinces = append(r.Provinces, province)
	}
	return r
}

func (e *Economy) reportProvince(l *Ledger, owner world.NationID, at world.Province, deposits []world.Deposit) ProvinceReport {
	id := at.ID
	p := *e.province(id) // A copy, whose lists stay as they are.
	if p.builder != owner {
		p.queue, p.newArtisans, p.newMasters, p.survey = nil, 0, 0, survey{}
		p.ruledArtisans, p.ruledMasters = 0, 0
	}
	if p.worker != owner {
		p.runs = nil
	}
	rules := e.nation(owner).rules
	r := ProvinceReport{ID: id, People: e.describe(&p), Slots: e.rules.balance.slots}
	r.FreeSlots = max(0, r.Slots-len(p.buildings)-len(p.queue))

	// None of these can fail, or the last economy tick would have.
	r.Labour, _ = e.labour(&p)
	fed := p
	fed.unfed = 0
	pleased := fed
	pleased.wanting = 0
	withFood, _ := e.labour(&fed)
	withAll, _ := e.labour(&pleased)
	r.LostToHunger, r.LostToWants = withFood-r.Labour, withAll-withFood

	for i, b := range p.buildings {
		building := BuildingReport{Building: e.rules.describe(b), New: i >= len(p.runs)}
		if !building.New && p.runs[i].limit != NoProduct {
			did := p.runs[i]
			o := &rules.buildings[b.kind].options[did.option]
			building.Level, building.Limit = did.level, did.limit
			if did.limit == LackOfInput {
				building.Lacking = o.inputs[did.input].asset
			}
			for _, out := range o.outputs {
				if did.level > 0 {
					building.Made = append(building.Made, Amount{out.asset, part(out.amount, did.level)})
				}
			}
			r.LabourUsed += partUp(o.labour, did.level)
		}
		if p.isBroken(i) { // Also before the next economy tick, and for a road.
			building = BuildingReport{Building: building.Building, Limit: Sabotaged}
		}
		r.Buildings = append(r.Buildings, building)
	}
	rests := NoWait // Why no work of any kind goes on in the province.
	switch {
	case at.Occupier != 0:
		rests = WaitForLiberation
	case e.nation(owner).stage() >= Insolvent:
		rests = WaitForCredit
	}
	for i, q := range p.queue {
		work := WorkReport{Work: e.rules.describeWork(q)}
		switch {
		case i > 0:
			work.Wait = WaitForTurn
		case rests != NoWait:
			work.Wait = rests
		case q.escrow == 0:
			work.Missing = missing(l, owner, e.rules.buildings[q.building.kind].cost)
			if len(work.Missing) == 0 && q.ruled { // Only the reserves stand in the way.
				work.Missing = e.short(l, owner, e.rules.buildings[q.building.kind].cost)
			}
			work.Wait = waitFor(work.Missing)
		}
		r.Queue = append(r.Queue, work)
	}
	training := func(ordered, ruled uint16, from kernel.Quantity, cost []amount) (t TrainingReport) {
		switch {
		case ordered == 0:
		case rests != NoWait:
			t.Wait = rests
		case p.hunger > 0:
			t.Wait = WaitForFood
		case from < kernel.One:
			t.Wait = WaitForWorkers
		default:
			t.Missing = missing(l, owner, cost)
			if len(t.Missing) == 0 && ruled >= ordered { // Only the reserves stand in the way.
				t.Missing = e.short(l, owner, cost)
			}
			t.Wait = waitFor(t.Missing)
		}
		return t
	}
	r.Survey = e.reportSurvey(l, owner, &p, rests)
	r.Move = e.reportMove(l, e.nation(owner), id, rests)
	r.Deposits = reportDeposits(owner, &p, deposits)
	r.Artisans = training(p.newArtisans, p.ruledArtisans, p.laborers, rules.artisanCost)
	r.Masters = training(p.newMasters, p.ruledMasters, p.artisans, rules.masterCost)

	for kind := range rules.buildings {
		rule := &rules.buildings[kind]
		if rule.locked {
			continue
		}
		suits := e.rules.suits(int(id)-1, rule)
		if !rule.extracts {
			if suits {
				r.CanBuild = append(r.CanBuild, Building{Key: rule.key})
			}
			continue
		}
		for choice := range rule.options {
			o := &rule.options[choice]
			if suits && !o.deposit || slices.ContainsFunc(deposits, func(d world.Deposit) bool { return p.free(owner, d, o) }) {
				r.CanBuild = append(r.CanBuild, Building{Key: rule.key, Good: o.outputs[0].asset})
			}
		}
	}
	return r
}

// missing returns what a nation lacks of a cost.
func missing(l *Ledger, nation world.NationID, cost []amount) []Amount {
	var list []Amount
	for _, c := range cost {
		if short := c.amount - l.Balance(NationAccount(nation), c.asset); short > 0 {
			list = append(list, Amount{c.asset, short})
		}
	}
	return list
}

func waitFor(missing []Amount) Wait {
	if len(missing) > 0 {
		return WaitForGoods
	}
	return NoWait
}
