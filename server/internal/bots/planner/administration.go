package planner

import "github.com/dobizz/imperyalismo/server/internal/content"

// roomKept is the least administrative capacity that is kept free.
const roomKept = 5

// farmRoom is the capacity that is kept free: what the people of the next farm need. A good farm needs more than the least.
// Without that much, the nation would build neither the farm nor a seat for it, and stop growing for good. The seat takes a
// slot itself, so there is no use in it if none is left for the farm.
func (t *plan) farmRoom() int64 {
	if t.free <= t.seatsHeld()+1 {
		return roomKept
	}
	_, makes := t.nextFarm()
	return max(roomKept, makes/t.rules.eats)
}

// administer adds a governor's seat before the nation outgrows what it can govern. The people grow until they
// eat all the food that is made, so what counts is the load that they will have then.
func (t *plan) administer() {
	if t.keeping() && t.loadSoon() <= t.capacity {
		return // It keeps the order, and does not prepare for growth.
	}
	if t.frozen || t.reckless() || t.loadSoon()+t.joinsSoon()+t.farmRoom() <= t.capacity {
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
