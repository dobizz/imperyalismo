package state

import (
	"errors"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what vassals mean for the rest of a match. See "Vassals and annexation" in docs/design/gameplay.md. The
// terms and the limits are in package diplomacy.

// realm tells the treaties how the land and the wars of a nation stand.
type realm struct{ state *State }

func (r realm) Landed(nation world.NationID) bool {
	for p := range r.state.World.Provinces() {
		if p.Owner == nation {
			return true
		}
	}
	return false
}

func (r realm) Occupied(nation world.NationID) bool {
	for _, id := range r.state.World.Occupied() {
		if p, _ := r.state.World.Province(id); p.Owner == nation {
			return true
		}
	}
	return false
}

// Fights leaves out the wars with a minor nation that the viewer does not know, as its view does.
func (r realm) Fights(nation, viewer world.NationID) bool {
	for w := range r.state.Wars.All() {
		var enemy world.NationID
		switch nation {
		case w.Aggressor:
			enemy = w.Defender
		case w.Defender:
			enemy = w.Aggressor
		default:
			continue
		}
		if nation == viewer || !r.state.World.IsMinor(enemy) || r.state.Courts.Met(viewer, enemy) {
			return true
		}
	}
	return false
}

// releaseVassal ends the vassalage of a nation by the will of its overlord.
type releaseVassal struct{ vassal string }

func decodeReleaseVassal(m *pb.ReleaseVassal) (order, error) {
	if m.GetNation() == "" {
		return nil, errors.New("the command names no nation")
	}
	return releaseVassal{m.GetNation()}, nil
}

// owns gives the same answer for a nation that is not in the match and for one that is not a vassal of the nation.
func (o releaseVassal) owns(s *State, nation world.NationID) bool {
	vassal, ok := s.nationByKey(nation, o.vassal)
	return ok && s.Treaties.Overlord(vassal) == nation
}

func (o releaseVassal) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	vassal, _ := s.nationByKey(nation, o.vassal)
	if err := s.Treaties.Release(tick, s.Relations, nation, vassal); err != nil {
		return 0, err
	}
	s.settleDuties(tick)
	return kernel.Accepted, nil
}

var _ diplomacy.Realm = realm{}
