package trial

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Growth is how the land of a nation with a bot changed, by its views.
type Growth struct {
	// Gained and Dropped count the provinces that it got and lost, whatever the reason. One can count several times.
	Gained  int `json:"gained"`
	Dropped int `json:"dropped"`
	// Most is the most provinces that it had at a time.
	Most int `json:"most"`
	// Days has the state at the end of each day, and that of the last view for the last one. A nation that lost has none after
	// that.
	Days []Day `json:"days"`

	minute int64
	held   map[string]bool
}

// Day is the state of a nation at the end of a day.
type Day struct {
	Provinces int `json:"provinces"`
	// Overextension is the load beyond the capacity, in percent of it, and Unrest the average of the provinces, from 0 to 100.
	Overextension int64   `json:"overextension"`
	Unrest        float64 `json:"unrest"`
}

// see notes what a view says, once for each minute of the economy.
func (g *Growth) see(view *pb.ViewSnapshot) {
	const minutes = int64(24 * kernel.Governance / kernel.Economy)
	minute := int64(view.GetTick()) / int64(kernel.Economy)
	if g.held != nil && minute == g.minute {
		return
	}
	g.minute = minute
	provinces := view.GetEconomy().GetProvinces()
	held, day := map[string]bool{}, Day{Provinces: len(provinces), Overextension: int64(view.GetEconomy().GetGovernance().GetOverextensionPercent())}
	for _, p := range provinces {
		held[p.GetProvince()] = true
		day.Unrest += float64(p.GetUnrest()) / float64(len(provinces))
		if g.held != nil && !g.held[p.GetProvince()] {
			g.Gained++
		}
	}
	for p := range g.held { // Only a count, so the order does not matter.
		if !held[p] {
			g.Dropped++
		}
	}
	g.held, g.Most = held, max(g.Most, len(held))
	if at := int(max(0, minute-1) / minutes); at < len(g.Days) {
		g.Days[at] = day
	} else {
		g.Days = append(g.Days, day)
	}
}
