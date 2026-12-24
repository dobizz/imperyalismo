package trade

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// policy is what one nation has decided about trade with another. Market.policies holds that of the nation at
// position a about the one at b at a × nations + b, and nothing where both are the same.
type policy struct {
	// set says that the nation has set a tariff. If not, tariff is 0 and the default counts.
	set    bool
	tariff uint8 // Percent.
	closed bool  // An embargo.
	// changed is the tick of the last change of the embargo, or 0 if there was none.
	changed kernel.Tick
}

func (x *Market) policy(a, b int) *policy { return &x.policies[a*len(x.nations)+b] }

// pair returns the positions of two different nations, and whether they are that.
func (x *Market) pair(a, b world.NationID) (int, int, bool) {
	i, first := x.position(a)
	j, second := x.position(b)
	return i, j, first && second && i != j
}

// SetTariff sets the tariff on what a nation buys from another, in percent. Nil goes back to the default. The
// result is Malformed for a tariff that the content does not allow.
func (x *Market) SetTariff(nation, partner world.NationID, percent *uint32) kernel.Result {
	a, b, ok := x.pair(nation, partner)
	if !ok {
		return kernel.InvalidTarget
	}
	p := x.policy(a, b)
	if percent == nil {
		p.set, p.tariff = false, 0
	} else {
		if int64(*percent) > x.rules.mostTariff {
			return kernel.Malformed
		}
		p.set, p.tariff = true, uint8(*percent) //nolint:gosec // At most 99.
	}
	x.revision++
	return kernel.Accepted
}

// SetEmbargo closes trade between two nations by the decision of the first, or takes that decision back. It
// stops all matching between them. Cargo that is under way arrives. Closing costs the relation of the two.
//
// The result is NotAble if the nation changed it for the same partner too short a time ago. Asking for what is
// so already changes nothing.
func (x *Market) SetEmbargo(
	relations *diplomacy.Relations, tick kernel.Tick, nation, partner world.NationID, closed bool,
) (kernel.Result, error) {
	a, b, ok := x.pair(nation, partner)
	if !ok {
		return kernel.InvalidTarget, nil
	}
	p := x.policy(a, b)
	if p.closed == closed {
		return kernel.Accepted, nil
	}
	if tick < x.free(p) {
		return kernel.NotAble, nil
	}
	if closed {
		if err := relations.Record(diplomacy.CauseEmbargo, nation, partner); err != nil {
			return 0, err
		}
	}
	p.closed, p.changed = closed, tick
	x.revision++
	return kernel.Accepted, nil
}

// free returns the tick from which the embargo can change again, or 0 if it never has.
func (x *Market) free(p *policy) kernel.Tick {
	if p.changed == 0 {
		return 0
	}
	return p.changed + x.rules.embargo
}

// open reports whether the nations at two positions may trade.
func (x *Market) open(m Match, a, b int) bool {
	return a != b && !x.policy(a, b).closed && !x.policy(b, a).closed &&
		!m.closed(x.nations[a], x.nations[b]) && !m.closed(x.nations[b], x.nations[a])
}

func (m Match) closed(nation, partner world.NationID) bool {
	return m.Closed != nil && m.Closed(nation, partner)
}

// tariff returns the percentage that the nation at one position takes of what it buys from that at another. A
// trade agreement limits it, whatever the nation has set.
func (x *Market) tariff(m Match, importer, partner int) int64 {
	percent := x.rules.tariff
	if p := x.policy(importer, partner); p.set {
		percent = int64(p.tariff)
	}
	if m.Agreement != nil && m.Agreement(x.nations[importer], x.nations[partner]) {
		percent = min(percent, x.rules.agreed)
	}
	return percent
}
