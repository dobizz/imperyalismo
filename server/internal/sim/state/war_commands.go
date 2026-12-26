package state

import (
	"errors"
	"fmt"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// declareWar starts a war with a nation, or gives it notice of one.
type declareWar struct{ other string }

func decodeDeclareWar(m *pb.DeclareWar) (order, error) {
	if m.GetNation() == "" {
		return nil, errors.New("the command names no nation")
	}
	return declareWar{m.GetNation()}, nil
}

// owns gives the same answer for a nation that is not in the match and for oneself.
func (o declareWar) owns(s *State, nation world.NationID) bool {
	other, ok := s.nationByKey(nation, o.other)
	return ok && other != nation
}

func (o declareWar) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	other, _ := s.nationByKey(nation, o.other)
	if s.ended(nation) || s.ended(other) {
		return kernel.NotAble, nil
	}
	if overlord := s.Treaties.Overlord(nation); overlord != 0 && overlord != other { // Everybody knows whose vassal it is.
		return kernel.NotAble, nil
	}
	// A nation that is out of the game declares no war. Whether the other one is bankrupt is not asked, which would tell.
	if s.out(nation) || s.Wars.MayDeclare(tick, nation, other) != nil || s.Duties.Notified(nation, other) {
		return kernel.NotAble, nil
	}
	return kernel.Accepted, s.openWar(tick, nation, other, 0)
}

// hostile reports whether the second nation is hostile to the first.
func (s *State) hostile(nation, other world.NationID) bool {
	if s.atWar != nil {
		return s.atWar(nation, other)
	}
	return s.Wars.AtWar(nation, other)
}

// tradeClosed reports whether a treaty, a war or an embargo of a Congress closes the trade of a nation with another. Minor
// nations have no part in a Congress, so it does not bind them.
func (s *State) tradeClosed(nation, partner world.NationID) bool {
	return s.Treaties.Bound(nation, partner) || s.Wars.AtWar(nation, partner) ||
		s.Congress.Embargoed(nation, partner) && !s.World.IsMinor(nation)
}

// hasCause reports whether a nation has a cause for war against another, from what it knows itself.
func (s *State) hasCause(tick kernel.Tick, nation, other world.NationID) bool {
	owner := func(id world.ProvinceID) (world.NationID, bool) { return s.vision.Vision().KnownOwner(nation, id) }
	return s.Wars.Causes(tick, nation, owner)&(1<<other) != 0
}

// startWar declares a war that may be declared, with all that follows. A war in defence of a partner always has a
// cause.
func (s *State) startWar(tick kernel.Tick, nation, other world.NationID, defence bool) error {
	caused := defence || s.hasCause(tick, nation, other) // Before the treaties that are broken now change anything.
	if err := s.Treaties.DeclareWar(tick, s.Ledger, s.Relations, nation, other); err != nil {
		return fmt.Errorf("declare war: %w", err)
	}
	if err := s.Wars.Declare(tick, nation, other, caused); err != nil {
		return fmt.Errorf("declare war: %w", err)
	}
	s.Courts.Offend(nation, other)
	cause := diplomacy.WarDeclared
	if !caused {
		cause = diplomacy.WarWithoutCause
		s.stirUnrest(nation)
	}
	s.Market.Touch()
	if err := s.Relations.Record(cause, nation, other); err != nil {
		return err
	}
	s.settleDuties(tick)
	s.callPartners(tick, nation, other, caused)
	return nil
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

// accept signs a treaty, and settles the peace or carries out the annexation that it may make.
func (s *State) accept(tick kernel.Tick, nation, other world.NationID, number uint32) error {
	war := s.Wars.AtWar(nation, other)
	treaty, _ := s.Treaties.Get(nation, other, number)
	vassal, heir := treaty.Annexes()
	if err := s.Treaties.Accept(tick, s.Ledger, s.Relations, nation, other, number); err != nil {
		return err
	}
	if vassal != 0 {
		return s.annex(tick, vassal, heir)
	}
	s.settleDuties(tick) // A new pact ends a notice, and a peace what the war called for.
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
// their IDs. One that is out of the game gains no land: its occupation ends instead.
func (s *State) transferOccupied(tick kernel.Tick) error {
	ceded := false
	for _, id := range s.World.Occupied() {
		p, _ := s.World.Province(id)
		if tick-p.Since < s.Wars.TransferAfter() {
			continue
		}
		if s.out(p.Occupier) {
			if err := s.World.Occupy(id, 0, 0); err != nil {
				return err
			}
			continue
		}
		if err := s.conquered(p.Owner, p.Occupier, id); err != nil {
			return fmt.Errorf("transfer: %w", err)
		}
		if err := s.Cede(id, p.Occupier, tick); err != nil {
			return fmt.Errorf("transfer: %w", err)
		}
		ceded = true
	}
	if !ceded {
		return nil
	}
	if err := s.endMinors(tick); err != nil {
		return err
	}
	return s.Ledger.Check()
}
