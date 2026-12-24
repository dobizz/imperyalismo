package economy

import (
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A survey finds the hidden deposits of a province. Its owner orders it, and it is one of the orders of the
// province, so it belongs to province.builder and is cancelled with them when the province changes owner.
// What it finds is for that nation alone, and for good.
//
// Nothing here before the end of a survey may depend on the deposits, because the nation sees it.

// survey is the order for a survey of a province. The zero value is none.
type survey struct {
	ordered bool
	// done is the number of economy ticks of work so far.
	done int64
	// escrow is the ID of the account that holds the cost, or 0 if it is not paid yet. It is a construction
	// account.
	escrow uint32
}

// SurveyCost returns what a survey costs and how many economy ticks it takes. [New] checks the numbers.
func SurveyCost(set *content.Set) (cost []Amount, ticks int64) {
	reader := balanceReader{set: set}
	money, ticks := reader.survey()
	return []Amount{{money.asset, money.amount}}, ticks
}

func (r *balanceReader) survey() (cost amount, ticks int64) {
	return amount{Money, kernel.Quantity(r.number("survey_money", 1, largeNumber))}, r.number("survey_ticks", 1, largeNumber)
}

// ProspectProvince orders a survey of a province, for its owner.
//
// The result is InvalidTarget if the nation has surveyed the province, or a survey of it is ordered.
func (e *Economy) ProspectProvince(l *Ledger, owner world.NationID, id world.ProvinceID) (kernel.Result, error) {
	e.revision++
	p := e.province(id)
	if err := e.dropForeignOrders(l, p, owner); err != nil {
		return 0, err
	}
	if p.survey.ordered || p.surveyed(owner) {
		return kernel.InvalidTarget, nil
	}
	p.builder = owner
	p.survey.ordered = true
	return kernel.Accepted, nil
}

// Prospecting reports whether a survey of the province is under way or waits, for the nation that ordered
// it.
func (e *Economy) Prospecting(owner world.NationID, id world.ProvinceID) bool {
	p := e.province(id)
	return p != nil && p.builder == owner && p.survey.ordered
}

// CancelProspecting ends a survey that is [Economy.Prospecting]. The nation gets back the part of the cost
// for the work that is not done, rounded down.
func (e *Economy) CancelProspecting(l *Ledger, id world.ProvinceID) error {
	e.revision++
	p := e.province(id)
	if err := e.refundSurvey(l, p.builder, p.survey); err != nil {
		return err
	}
	p.survey = survey{}
	return nil
}

func (e *Economy) refundSurvey(l *Ledger, to world.NationID, s survey) error {
	if s.escrow == 0 {
		return nil
	}
	return refundPart(l, to, s.escrow, []amount{e.rules.balance.surveyCost}, s.done, e.rules.balance.surveyTicks)
}

// surveyed reports whether the nation knows every deposit of the province.
func (p *province) surveyed(nation world.NationID) bool {
	_, found := slices.BinarySearch(p.surveyedBy, nation)
	return found
}

// prospect does one economy tick of work on every survey. Like a building, a survey sets its whole cost
// aside first, waits until the nation has it, and rests while the nation is insolvent. The provinces take
// turns by ID.
func (e *Economy) prospect(w *world.World, l *Ledger) error {
	cost, ticks := e.rules.balance.surveyCost, e.rules.balance.surveyTicks
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		p := &e.provinces[i]
		if err := e.dropForeignOrders(l, p, owner); err != nil {
			return err
		}
		if occupied[i] || !p.survey.ordered || e.nation(owner).stage() >= Insolvent {
			continue
		}
		s := &p.survey
		if s.escrow == 0 {
			if l.Balance(NationAccount(owner), cost.asset) < cost.amount {
				continue
			}
			e.lastEscrow++
			s.escrow = e.lastEscrow
			if err := l.Move(Transfer{NationAccount(owner), ConstructionAccount(s.escrow), cost.asset, cost.amount, Escrow}); err != nil {
				return err
			}
		}
		if s.done++; s.done < ticks {
			continue
		}
		if err := l.Move(Transfer{ConstructionAccount(s.escrow), Outside, cost.asset, cost.amount, Construction}); err != nil {
			return err
		}
		at, _ := slices.BinarySearch(p.surveyedBy, owner) // It is not there, or nobody could have ordered this.
		p.surveyedBy = slices.Insert(p.surveyedBy, at, owner)
		p.survey = survey{}
	}
	return nil
}

// SurveyReport describes the survey of a province for its owner.
type SurveyReport struct {
	// Finished is set if the nation has surveyed the province. Then nothing else is.
	Finished bool
	// Ordered is set while a survey is under way or waits. Done and Time are economy ticks.
	Ordered    bool
	Done, Time int64
	Wait       Wait
	Missing    []Amount // What the nation lacks, if Wait is WaitForGoods.
}

// DepositReport is a deposit that the owner of its province knows.
type DepositReport struct {
	Good Asset
	Hex  world.Hex
	// Hidden is set for a deposit that only a survey shows.
	Hidden bool
	// Used is set if a building stands on it or is going to.
	Used bool
}

// reportSurvey takes the province as its owner sees it, without the orders of others.
func (e *Economy) reportSurvey(l *Ledger, owner world.NationID, p *province, insolvent bool) SurveyReport {
	switch {
	case p.surveyed(owner):
		return SurveyReport{Finished: true}
	case !p.survey.ordered:
		return SurveyReport{}
	}
	r := SurveyReport{Ordered: true, Done: p.survey.done, Time: e.rules.balance.surveyTicks}
	switch {
	case insolvent:
		r.Wait = WaitForCredit
	case p.survey.escrow == 0:
		r.Missing = missing(l, owner, []amount{e.rules.balance.surveyCost})
		r.Wait = waitFor(r.Missing)
	}
	return r
}

// reportDeposits returns what the owner knows of the deposits of a province: those that everyone can see,
// those under its buildings, and all of them once it has surveyed the province.
func reportDeposits(owner world.NationID, p *province, deposits []world.Deposit) []DepositReport {
	var list []DepositReport
	for _, d := range deposits {
		used := p.uses(d.ID)
		if d.Hidden && !used && !p.surveyed(owner) {
			continue
		}
		list = append(list, DepositReport{Good: Asset(d.Good), Hex: d.Hex, Hidden: d.Hidden, Used: used})
	}
	return list
}

// surveyState codes the surveys and what they found, which version 3 of the snapshots added.
func (e *Economy) surveyState(c *kernel.Coder) {
	for i := range e.provinces {
		p := &e.provinces[i]
		kernel.CodeList(c, &p.surveyedBy, kernel.CodeInt[world.NationID])
		c.Bool(&p.survey.ordered)
		kernel.CodeInt(c, &p.survey.done)
		kernel.CodeInt(c, &p.survey.escrow)
	}
}

func (e *Economy) validateSurvey(w *world.World, l *Ledger, at world.Province, paid map[uint32]bool) error {
	p := &e.provinces[at.ID-1]
	for i, id := range p.surveyedBy {
		if _, ok := w.Nation(id); !ok || at.Sea || i > 0 && p.surveyedBy[i-1] >= id {
			return errors.New("impossible surveys")
		}
	}
	s := p.survey
	if !s.ordered {
		if s != (survey{}) {
			return errors.New("work on a survey that nobody ordered")
		}
		return nil
	}
	if _, ok := w.Nation(p.builder); !ok || at.Sea || p.surveyed(p.builder) {
		return errors.New("a survey that nobody can have ordered")
	}
	if s.done < 0 || s.done >= e.rules.balance.surveyTicks || s.escrow == 0 && s.done != 0 {
		return errors.New("a survey with impossible progress")
	}
	if s.escrow == 0 {
		return nil
	}
	if paid[s.escrow] || s.escrow > e.lastEscrow {
		return errors.New("a survey with a wrong account")
	}
	paid[s.escrow] = true
	return checkHeld(l, s.escrow, []amount{e.rules.balance.surveyCost})
}
