package state

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Cede gives a land province to another nation, or to nobody with 0, at the current tick. It is the only way
// by which a province changes hands in a match: a rebellion, an occupation that has lasted long enough, and later
// annexation.
//
// What the old owner ordered there ends, and what was set aside for it goes back to that nation as when it
// cancels it. An occupation and the sieges of its town end. The people, buildings and units stay. Everything else
// follows from the owner in the world.
func (s *State) Cede(id world.ProvinceID, to world.NationID, tick kernel.Tick) error {
	at, ok := s.World.Province(id)
	if ok && at.Owner == to && !at.Sea {
		return nil
	}
	// Checked first, so that nothing changes if the province or nation is not there.
	if !ok || at.Sea {
		return fmt.Errorf("cede province %d: %w", id, world.ErrNoLand)
	}
	if _, known := s.World.Nation(to); !known && to != 0 {
		return fmt.Errorf("cede province %d to %d: %w", id, to, world.ErrNoNation)
	}
	if err := s.Military.HandOver(s.Economy, s.Ledger, id); err != nil {
		return fmt.Errorf("cede province %d: recruits: %w", id, err)
	}
	if err := s.Economy.HandOver(s.Ledger, id, to, tick); err != nil {
		return fmt.Errorf("cede province %d: orders: %w", id, err)
	}
	s.Military.EndSieges(id)
	s.Wars.Regained(to, id)
	if err := s.World.Occupy(id, 0, 0); err != nil {
		return fmt.Errorf("cede province %d: %w", id, err)
	}
	return s.World.SetOwner(id, to)
}
