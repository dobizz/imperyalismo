package state

import (
	"errors"
	"fmt"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about peace conferences: their commands, and what a settlement does. See "Peace conferences" in
// docs/design/gameplay.md. Package diplomacy decides who gets what.

// maxDemands is far more provinces than the content lets a nation demand. It only keeps commands small.
const maxDemands = 64

type openConference struct{ enemy string }

func decodeOpenConference(m *pb.OpenConference) (order, error) {
	if m.GetNation() == "" {
		return nil, errMissing
	}
	return openConference{m.GetNation()}, nil
}

func (o openConference) owns(s *State, nation world.NationID) bool {
	enemy, ok := s.nationByKey(nation, o.enemy)
	return ok && enemy != nation
}

func (o openConference) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	enemy, _ := s.nationByKey(nation, o.enemy)
	if s.bankrupt(nation) {
		return kernel.NotAble, nil
	}
	return conferenceResult(s.Conferences.Open(tick, s.Wars, nation, enemy))
}

// conferenceResult turns what a player did wrong into a result. Any other error stops the match.
func conferenceResult(err error) (kernel.Result, error) {
	switch {
	case err == nil:
		return kernel.Accepted, nil
	case errors.Is(err, diplomacy.ErrTerms):
		return kernel.Malformed, nil
	case errors.Is(err, diplomacy.ErrNoConference):
		return kernel.InvalidTarget, nil
	case errors.Is(err, diplomacy.ErrConference), errors.Is(err, diplomacy.ErrDemands),
		errors.Is(err, diplomacy.ErrCannotPay), errors.Is(err, diplomacy.ErrCredit):
		return kernel.NotAble, nil
	}
	return 0, err
}

type setDemands struct {
	enemy     string
	provinces []string
	money     kernel.Quantity
}

func decodeSetDemands(m *pb.SetDemands) (order, error) {
	if m.GetNation() == "" || m.GetMoney() < 0 {
		return nil, errMissing
	}
	if len(m.GetProvinces()) > maxDemands {
		return nil, errTooMany
	}
	return setDemands{m.GetNation(), m.GetProvinces(), kernel.Quantity(m.GetMoney())}, nil
}

// owns leaves the rest to apply. It gives the same answer for a nation that does not exist and for one without a
// conference.
func (o setDemands) owns(s *State, nation world.NationID) bool {
	_, ok := s.nationByKey(nation, o.enemy)
	return ok
}

// apply looks only at what the nation knows of the provinces, or a refusal would tell who has them now.
func (o setDemands) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	enemy, _ := s.nationByKey(nation, o.enemy)
	if s.bankrupt(nation) {
		return kernel.NotAble, nil
	}
	demands := diplomacy.Demands{Money: o.money}
	for _, key := range o.provinces {
		id, _ := ownProvince(s, nation, key)
		if owner, ok := s.vision.Vision().KnownOwner(nation, id); id == 0 || !ok || owner != enemy {
			return kernel.InvalidTarget, nil
		}
		demands.Provinces = append(demands.Provinces, id)
	}
	return conferenceResult(s.Conferences.Demand(tick, s.World, s.Wars, nation, enemy, demands))
}

// answerConference is the answer of the nation that the conference is on.
type answerConference struct {
	accept   bool
	revision kernel.Tick
}

// owns leaves the check to apply.
func (answerConference) owns(*State, world.NationID) bool { return true }

func (o answerConference) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if s.bankrupt(nation) { // It can sign no treaty either.
		return kernel.NotAble, nil
	}
	if !o.accept {
		return conferenceResult(s.Conferences.Close(tick, nation, true))
	}
	agreed, err := s.Conferences.Agreed(tick, s.World, s.Wars, s.bankrupt, nation, o.revision)
	if err != nil {
		return conferenceResult(err)
	}
	// It is the only step that can be refused, so it comes first.
	if err := s.Treaties.PayForPeace(s.Ledger, agreed); err != nil {
		return conferenceResult(err)
	}
	if err := s.Conferences.Close(tick, nation, false); err != nil {
		return 0, err
	}
	return kernel.Accepted, s.settle(tick, agreed, false)
}

// settle hands over the provinces of a settlement and makes peace between the nation and all who took part. Provinces
// that the nation lost to an occupation, by saying nothing, are a cause for war later, as when an occupation lasts long
// enough. Those that it signed away are not.
func (s *State) settle(tick kernel.Tick, x diplomacy.Settlement, conquered bool) error {
	for _, a := range x.Awards {
		for _, id := range a.Provinces {
			if conquered {
				if err := s.conquered(x.Enemy, a.Nation, id); err != nil {
					return fmt.Errorf("peace conference: %w", err)
				}
			}
			if err := s.Cede(id, a.Nation, tick); err != nil {
				return fmt.Errorf("peace conference: %w", err)
			}
		}
	}
	for _, a := range x.Awards {
		if err := s.Treaties.MakePeace(tick, s.Ledger, s.Relations, a.Nation, x.Enemy); err != nil {
			return fmt.Errorf("peace conference: %w", err)
		}
		if err := s.settlePeace(a.Nation, x.Enemy); err != nil {
			return fmt.Errorf("peace conference: %w", err)
		}
	}
	s.settleDuties(tick)
	if err := s.endMinors(tick); err != nil {
		return err
	}
	return s.Ledger.Check()
}

// runConferences ends the conferences whose time is over, and brings the others up to date.
func (s *State) runConferences(tick kernel.Tick) error {
	for {
		x, ok := s.Conferences.Due(tick, s.World, s.Wars, s.bankrupt)
		if !ok {
			break
		}
		if err := s.settle(tick, x, true); err != nil {
			return err
		}
	}
	s.Conferences.Update(tick, s.World, s.Wars, s.bankrupt)
	return nil
}

// peaceBook shows vision the points of wars and the conferences.
type peaceBook struct{ state *State }

func (b peaceBook) Scores(nation world.NationID) []diplomacy.Score {
	return b.state.Wars.Scores(nation)
}

func (b peaceBook) OpenFrom(nation, enemy world.NationID) kernel.Tick {
	return b.state.Conferences.OpenFrom(b.state.Wars, nation, enemy)
}

func (b peaceBook) Sheets(nation world.NationID) []diplomacy.Sheet {
	return b.state.Conferences.Sheets(b.state.World, b.state.Wars, nation)
}

// Revision is a sum of two numbers that only grow.
func (b peaceBook) Revision() uint64 { return b.state.Wars.Revision() + b.state.Conferences.Revision() }
