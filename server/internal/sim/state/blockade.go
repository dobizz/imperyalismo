package state

import (
	"fmt"
	"iter"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// blockade closes and opens the ports by where the fleets are now, and lets the fleets take the cargo within their
// reach. It does something once in a round of combat, so an economy tick always finds the ports as they are.
func (s *State) blockade(sight military.Sight, tick kernel.Tick) error {
	if tick%military.RoundTicks != 0 {
		return nil
	}
	raiders := s.Military.Blockade(s.World, sight, tick)
	for p := range s.World.Provinces() {
		if !p.Sea { // Most stay as they are, which costs nothing.
			s.Economy.SetBlockade(s.World, p.ID, s.Military.Blockaded(p.ID))
		}
	}
	if raiders == nil {
		return nil
	}
	for _, c := range s.Market.Cargoes(s.World, tick) { // Oldest first.
		captor := raiders.Captor(c.Buyer, c.Hex)
		if captor == 0 {
			continue
		}
		if err := s.Market.Capture(s.Ledger, tick, c.ID, captor, raiders.Witnessed(c.Buyer, captor, c.Hex)); err != nil {
			return fmt.Errorf("raid: %w", err)
		}
	}
	return nil
}

// blockadeBook shows vision the blockades, and whether there is a port to close.
type blockadeBook struct{ state *State }

func (b blockadeBook) Blockades() iter.Seq[world.Blockade] {
	return func(yield func(world.Blockade) bool) {
		for x := range b.state.Military.Blockades() {
			x.Port = b.state.Economy.HasPort(x.Province)
			if !yield(x) {
				return
			}
		}
	}
}
