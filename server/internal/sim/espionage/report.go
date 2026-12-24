package espionage

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Report is what a nation may know of espionage. It is made for package vision, which decides what players get.
type Report struct {
	RecruitPrice kernel.Quantity
	MostSpies    int
	Missions     []Terms
	Spies        []SpyReport // By number.
	Entries      []Entry     // Oldest first.
}

// Terms says what a mission takes. They are the same for everybody.
type Terms struct {
	Mission Mission
	Price   kernel.Quantity
	Minutes int64
}

// SpyReport describes a spy for its owner.
type SpyReport struct {
	Number uint32
	Skill  int
	Duty   Mission
	// The rest up to Until is about a mission abroad.
	Target     world.NationID
	Province   world.ProvinceID
	Technology string
	Until      kernel.Tick
	Chances    []Chance // Of every mission abroad with the skill of the spy.
}

// Chance is how a mission may end, in percent.
type Chance struct {
	Mission Mission
	Success int64 // Exactly the chance that is used.
	// Capture is the least that the chance of capture can be. Counter-spies raise it, and nobody is told.
	Capture int64
}

// Report returns the espionage of a nation. It is empty if there is no such nation.
func (e *Espionage) Report(id world.NationID) Report {
	n := e.nation(id)
	if n == nil {
		return Report{}
	}
	r := Report{RecruitPrice: e.rules.recruitPrice, MostSpies: e.rules.mostSpies, Entries: slices.Clone(n.entries)}
	for m := range Mission(missionCount) {
		if rule := &e.rules.missions[m]; m.away() {
			r.Missions = append(r.Missions, Terms{m, rule.price, rule.minutes})
		}
	}
	for _, s := range n.spies {
		report := SpyReport{
			Number: s.number, Skill: int(s.skill), Duty: s.duty, Target: s.target, Province: s.province,
			Technology: string(s.technology), Until: s.until,
		}
		for _, t := range r.Missions {
			report.Chances = append(report.Chances, Chance{
				Mission: t.Mission, Success: e.rules.success(t.Mission, s.skill), Capture: e.rules.capture(t.Mission, 0),
			})
		}
		r.Spies = append(r.Spies, report)
	}
	return r
}
