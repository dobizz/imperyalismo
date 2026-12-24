package state

import (
	"errors"
	"fmt"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// declareWar starts a war with a nation.
type declareWar struct{ other string }

func decodeDeclareWar(m *pb.DeclareWar) (order, error) {
	if m.GetNation() == "" {
		return nil, errors.New("the command names no nation")
	}
	return declareWar{m.GetNation()}, nil
}

// owns gives the same answer for a nation that is not in the match and for oneself.
func (o declareWar) owns(s *State, nation world.NationID) bool {
	other, ok := s.nationByKey(o.other)
	return ok && other != nation
}

func (o declareWar) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	other, _ := s.nationByKey(o.other)
	// A bankrupt nation is out of the game. Whether the other one is bankrupt is not asked, which would tell.
	if s.Economy.Finances(s.Ledger, nation).Stage == economy.Bankrupt || s.Wars.MayDeclare(tick, nation, other) != nil {
		return kernel.NotAble, nil
	}
	// Task P6-04 gives a non-aggression pact 12 hours of notice: the war would be booked here, and start then.
	return kernel.Accepted, s.startWar(tick, nation, other)
}

// hostile reports whether the second nation is hostile to the first.
func (s *State) hostile(nation, other world.NationID) bool {
	if s.atWar != nil {
		return s.atWar(nation, other)
	}
	return s.Wars.AtWar(nation, other)
}

// tradeClosed reports whether a treaty or a war closes the trade of a nation with another.
func (s *State) tradeClosed(nation, partner world.NationID) bool {
	return s.Treaties.Bound(nation, partner) || s.Wars.AtWar(nation, partner)
}

// hasCause reports whether a nation has a cause for war against another, from what it knows itself.
func (s *State) hasCause(tick kernel.Tick, nation, other world.NationID) bool {
	owner := func(id world.ProvinceID) (world.NationID, bool) { return s.vision.Vision().KnownOwner(nation, id) }
	return s.Wars.Causes(tick, nation, owner)&(1<<other) != 0
}

// startWar declares a war that may be declared, with all that follows.
func (s *State) startWar(tick kernel.Tick, nation, other world.NationID) error {
	caused := s.hasCause(tick, nation, other) // Before the treaties that are broken now change anything.
	if err := s.Treaties.DeclareWar(tick, s.Ledger, s.Relations, nation, other); err != nil {
		return fmt.Errorf("declare war: %w", err)
	}
	if err := s.Wars.Declare(tick, nation, other, caused); err != nil {
		return fmt.Errorf("declare war: %w", err)
	}
	cause := diplomacy.WarDeclared
	if !caused {
		cause = diplomacy.WarWithoutCause
		s.stirUnrest(nation)
	}
	s.Market.Touch()
	return s.Relations.Record(cause, nation, other)
}

// stirUnrest adds to the unrest of each province of a nation that declared war without a cause. As always, the
// unrest of an occupied province stands still.
func (s *State) stirUnrest(nation world.NationID) {
	for p := range s.World.Provinces() {
		if p.Owner == nation && p.Occupier == 0 {
			s.Economy.SetUnrest(s.World, p.ID, s.Economy.Unrest(p.ID)+s.Wars.Unrest())
		}
	}
}

// accept signs a treaty, and settles the peace that it may make.
func (s *State) accept(tick kernel.Tick, nation, other world.NationID, number uint32) error {
	war := s.Wars.AtWar(nation, other)
	if err := s.Treaties.Accept(tick, s.Ledger, s.Relations, nation, other, number); err != nil {
		return err
	}
	if !war || s.Wars.AtWar(nation, other) {
		return nil
	}
	return s.settlePeace(nation, other)
}

// settlePeace ends what two nations that have made peace do against each other: the sieges, the orders to
// attack, and the occupations, whose land its owner controls again.
func (s *State) settlePeace(a, b world.NationID) error {
	s.Military.EndHostilities(s.World, a, b)
	for _, id := range s.World.Occupied() {
		p, _ := s.World.Province(id)
		if p.Owner == a && p.Occupier == b || p.Owner == b && p.Occupier == a {
			if err := s.World.Occupy(id, 0, 0); err != nil {
				return err
			}
		}
	}
	s.Market.Touch()
	return nil
}

// transferOccupied gives each province that has been occupied long enough to its occupier, in the order of
// their IDs. A bankrupt nation gains no land: its occupation ends instead.
func (s *State) transferOccupied(tick kernel.Tick) error {
	ceded := false
	for _, id := range s.World.Occupied() {
		p, _ := s.World.Province(id)
		if tick-p.Since < s.Wars.TransferAfter() {
			continue
		}
		if s.Economy.Finances(s.Ledger, p.Occupier).Stage == economy.Bankrupt {
			if err := s.World.Occupy(id, 0, 0); err != nil {
				return err
			}
			continue
		}
		s.Wars.Conquered(p.Owner, p.Occupier, id)
		if err := s.Cede(id, p.Occupier, tick); err != nil {
			return fmt.Errorf("transfer: %w", err)
		}
		ceded = true
	}
	if !ceded {
		return nil
	}
	return s.Ledger.Check()
}
