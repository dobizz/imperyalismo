package planner

import "github.com/dobizz/imperyalismo/server/internal/content"

// roomKept is the administrative capacity that is kept free: what the people of one more farm need.
const roomKept = 5

// administer adds a governor's seat before the nation outgrows what it can govern. The people grow until they
// eat all the food that is made, so what counts is the load that they will have then.
func (t *plan) administer() {
	if t.frozen || t.loadSoon()+t.joinsSoon()+roomKept <= t.capacity {
		return
	}
	seat := t.rules.withRole(content.RoleGovernor)
	if seat == nil {
		return
	}
	possible := true
	for _, c := range seat.cost {
		if c.good != money && t.stock[c.good] < c.amount && t.flow[c.good] <= 0 {
			t.wanted[c.good] = c.amount - t.stock[c.good]
			possible = false // There is no use in saving money for it.
		}
	}
	if at := t.site(seat, "", 0); at != nil && possible {
		t.build(step{seat, "", at}, false)
	}
}
