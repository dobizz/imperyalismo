package planner

import pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"

const (
	foodKept    = 240 // Minutes that the stock of food should last.
	foodAtLeast = 90  // Below this many, the nation buys.
	// moreFood is the percentage of what is eaten that is to be made, so that births are never held back. A
	// province grows by less than 2% an hour, and a farm is built in less.
	moreFood = 112
	// workFarm is the least labour that an urgent farm needs.
	workFarm = unit / 2
)

// foodLasts returns for how many minutes the food lasts if none is made.
func (n *nation) foodLasts() int64 {
	if n.eaten == 0 {
		return foodKept
	}
	return n.foodStock() / n.eaten
}

func (n *nation) foodStock() (total int64) {
	for _, good := range n.rules.goods {
		if n.rules.food[good] {
			total += n.stock[good]
		}
	}
	return total
}

// feed makes sure that at least as much food is made as is eaten, whatever that costs.
func (t *plan) feed() {
	t.hurry = true
	defer func() { t.hurry = false }()
	for t.foodNow < t.eaten {
		s, _ := t.farm(workFarm)
		if s.at == nil || !t.build(s, true) {
			break
		}
	}
	if t.foodNow >= t.eaten && !t.hungry {
		return
	}
	for _, p := range t.provinces { // A farm does not wait for anything else.
		queue := p.view.GetQueue()
		for i, q := range queue {
			if i > 0 && t.rules.food[q.GetGood()] && !t.rules.food[queue[0].GetGood()] {
				t.order(&pb.Command{Intention: &pb.Command_MoveConstruction{MoveConstruction: &pb.MoveConstruction{
					Province: p.key, Construction: q.GetId(),
				}}})
				break
			}
		}
	}
}

// addFarm lets the nation grow, as far as it can govern the people whom the farm feeds.
func (t *plan) addFarm() {
	enough := t.foodSoon >= t.eaten*moreFood/100+2*unit
	capacity := t.capacity
	if t.lastTimber() {
		// The wood for farms has to be used before a sawmill takes it all, and the seat comes after that.
		capacity, enough = capacity+t.rules.seatCapacity, false
	}
	if enough || t.free <= t.seatsHeld() {
		return
	}
	if s, makes := t.nextFarm(); s.at != nil && (t.reckless() || t.loadSoon()+makes/t.rules.eats <= capacity) {
		t.build(s, false)
	}
}

// nextFarm returns the farm with which the nation grows, and what it would make.
func (t *plan) nextFarm() (s step, makes int64) {
	if s, makes = t.farm(2 * unit); s.at == nil { // The people whom it feeds make good what it takes from other work.
		s, makes = t.farm(-workFarm)
	}
	return s, makes
}
