package diplomacy

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Figures is what an embassy says about its host. Every number is rounded, see [Round].
type Figures struct {
	Provinces int64
	// Population is in thousandths of a unit of population.
	Population int64
	// Money and Income, which is per hour, are in thousandths of a ducat. Money is 0 for a nation in debt.
	Money, Income      int64
	Soldiers, Warships int64
}

func (f *Figures) all() []*int64 {
	return []*int64{&f.Provinces, &f.Population, &f.Money, &f.Income, &f.Soldiers, &f.Warships}
}

// Round rounds to one significant digit, with halves away from zero. Numbers below 0 count as 0.
func Round(n int64) int64 {
	n = max(n, 0)
	unit := int64(1)
	for n/unit >= 10 {
		unit *= 10
	}
	digit := n / unit
	if n%unit >= unit-n%unit { // Never for a number that starts with 9 and has the most digits that fit.
		digit++
	}
	return digit * unit
}

// Sighting is what a nation knows of the host of one of its embassies.
type Sighting struct {
	Host world.NationID
	// Tick is when the figures were taken.
	Tick    kernel.Tick
	Figures Figures
}

// embassyReport holds the figures of the two nations of an embassy: of the lower ID first. It is there only
// while the embassy is in force.
type embassyReport struct {
	low, high world.NationID
	tick      kernel.Tick
	figures   [2]Figures
}

func (r embassyReport) compare(s embassyReport) int {
	return cmp.Or(cmp.Compare(r.low, s.low), cmp.Compare(r.high, s.high))
}

// Observe takes the figures of the hosts of all embassies. Call it at the governance cadence, so that the
// figures do not show single trades or recruits. A new embassy shows nothing until then. figures returns the
// exact numbers, which are not kept.
func (t *Treaties) Observe(tick kernel.Tick, figures func(world.NationID) Figures) {
	rounded := func(n world.NationID) Figures {
		f := figures(n)
		for _, x := range f.all() {
			*x = Round(*x)
		}
		return f
	}
	var reports []embassyReport
	for _, treaty := range t.list {
		if treaty.inForce(kindEmbassy) {
			low, high := min(treaty.Proposer, treaty.Recipient), max(treaty.Proposer, treaty.Recipient)
			reports = append(reports, embassyReport{low, high, tick, [2]Figures{rounded(low), rounded(high)}})
		}
	}
	slices.SortFunc(reports, embassyReport.compare) // A pair has one embassy at most.
	if len(reports) > 0 || len(t.reports) > 0 {
		t.reports = reports
		t.revision++
	}
}

// Sightings returns what a nation knows through its embassies, in the order of the host IDs.
func (t *Treaties) Sightings(nation world.NationID) []Sighting {
	var list []Sighting
	for _, r := range t.reports {
		switch nation {
		case r.low:
			list = append(list, Sighting{r.high, r.tick, r.figures[1]})
		case r.high:
			list = append(list, Sighting{r.low, r.tick, r.figures[0]})
		}
	}
	slices.SortFunc(list, func(a, b Sighting) int { return cmp.Compare(a.Host, b.Host) })
	return list
}

// forget drops the figures of embassies that have ended.
func (t *Treaties) forget() {
	t.reports = slices.DeleteFunc(t.reports, func(r embassyReport) bool { return !t.Embassy(r.low, r.high) })
}

// StateEmbassies codes the figures. It is apart from [Treaties.State] because version 7 of snapshots added it,
// and must be coded after that.
func (t *Treaties) StateEmbassies(c *kernel.Coder) {
	kernel.CodeList(c, &t.reports, func(c *kernel.Coder, r *embassyReport) {
		kernel.CodeInt(c, &r.low)
		kernel.CodeInt(c, &r.high)
		kernel.CodeInt(c, &r.tick)
		for i := range r.figures {
			for _, x := range r.figures[i].all() {
				kernel.CodeInt(c, x)
			}
		}
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	for i, r := range t.reports {
		valid := r.low < r.high && r.tick >= 0 && t.Embassy(r.low, r.high) && (i == 0 || t.reports[i-1].compare(r) < 0)
		for j := range r.figures {
			for _, x := range r.figures[j].all() {
				valid = valid && *x == Round(*x)
			}
		}
		if !valid {
			c.Fail("the figures of an embassy are not valid")
			return
		}
	}
}
