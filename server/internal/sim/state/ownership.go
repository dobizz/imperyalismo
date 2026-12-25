package state

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// cedeAll gives all provinces of a nation to another, in the order of their IDs.
func (s *State) cedeAll(tick kernel.Tick, from, to world.NationID) error {
	var land []world.ProvinceID
	for p := range s.World.Provinces() {
		if p.Owner == from {
			land = append(land, p.ID)
		}
	}
	for _, id := range land {
		if err := s.Cede(id, to, tick); err != nil {
			return err
		}
	}
	return nil
}

// bequeath gives all money and goods of a nation to the one that annexes it.
func (s *State) bequeath(from, heir world.NationID) error {
	account := economy.NationAccount(from)
	var estate []economy.Transfer
	for asset, amount := range s.Ledger.Balances(account) {
		estate = append(estate, economy.Transfer{
			From: account, To: economy.NationAccount(heir), Asset: asset, Amount: amount, Reason: economy.Annexation,
		})
	}
	return s.Ledger.Move(estate...)
}

// Cede gives a land province to another nation, or to nobody with 0, at the current tick. It is the only way
// by which a province changes hands in a match: a rebellion, an occupation that has lasted long enough, and
// an annexation.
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
