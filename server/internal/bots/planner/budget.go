package planner

// budget is what the nation can still spend in a decision. The parts of the planner share it, and the order
// in which they run is their priority.
type budget struct {
	have map[string]int64
	// keep is the reserve against bad hours. Only what is urgent may touch it.
	keep map[string]int64
}

func (b *budget) covers(cost []amount, urgent bool) bool {
	for _, c := range cost {
		have := b.have[c.good]
		if !urgent {
			have -= b.keep[c.good]
		}
		if have < c.amount {
			return false
		}
	}
	return true
}

// spend takes a cost out of the budget. If it does not cover the cost, that is taken too, so that what comes
// later cannot use up what this one is saving for.
func (b *budget) spend(cost []amount, urgent bool) bool {
	ok := b.covers(cost, urgent)
	for _, c := range cost {
		b.have[c.good] -= c.amount
	}
	return ok
}
