package world

import "github.com/dobizz/imperyalismo/server/internal/sim/kernel"

// March is a unit on its way, as far as anybody can see it. The rules of movement are in sim/military.
type March struct {
	Unit UnitID
	// From and To are the ticks at which the step to the first hex of the route began and will end.
	From, To kernel.Tick
	// Route holds the hexes that the unit still has to enter. It has at least one, and each is next to the
	// one before, starting next to the unit. Nobody may change it.
	Route []Hex
}
