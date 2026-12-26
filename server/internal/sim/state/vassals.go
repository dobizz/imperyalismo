package state

import (
	"errors"
	"fmt"
	"iter"
	"slices"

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

// ended reports whether a nation is a part of another one now, has no land any more, or is a minor one that has ended. Everybody who knows it is
// told that. It signs no treaty and has no war any more, so that nothing can become its own again.
func (s *State) ended(nation world.NationID) bool {
	if s.World.IsMinor(nation) {
		return s.Courts.Fate(nation) != diplomacy.Free
	}
	_, lost := s.Roll.Fall(nation)
	return lost || s.Annals.Has(nation) // It loses at the end of the tick in which it is annexed.
}

// annex makes a vassal a part of its overlord, after both have signed that. All that the vassal has goes over in this
// one step, and what it has begun ends. An error stops the match, so nothing is ever left half done.
//
// The nation stays in the match without land, and loses at the end of the tick.
func (s *State) annex(tick kernel.Tick, vassal, heir world.NationID) error {
	list := s.Treaties.Vassals()
	at := slices.IndexFunc(list, func(v diplomacy.Vassal) bool { return v.Nation == vassal && v.Overlord == heir })
	if at < 0 { // The treaties do not let that happen.
		return fmt.Errorf("annex nation %d: %w", vassal, diplomacy.ErrAnnexation)
	}
	// First all that gives something back to the vassal, or takes from it.
	s.Standing.Clear(vassal)
	if err := s.Market.CancelAll(s.Ledger, vassal); err != nil {
		return fmt.Errorf("annex nation %d: offers: %w", vassal, err)
	}
	if err := s.Treaties.Dissolve(s.Ledger, vassal); err != nil {
		return fmt.Errorf("annex nation %d: treaties: %w", vassal, err)
	}
	if err := s.cedeAll(tick, vassal, heir); err != nil {
		return fmt.Errorf("annex nation %d: %w", vassal, err)
	}
	if err := s.Market.Inherit(s.Ledger, vassal, heir); err != nil {
		return fmt.Errorf("annex nation %d: cargo: %w", vassal, err)
	}
	if err := s.bequeath(vassal, heir); err != nil {
		return fmt.Errorf("annex nation %d: %w", vassal, err)
	}
	if err := s.Economy.Inherit(vassal, heir); err != nil {
		return fmt.Errorf("annex: %w", err)
	}
	if err := s.Military.Inherit(s.World, vassal, heir); err != nil {
		return fmt.Errorf("annex nation %d: units: %w", vassal, err)
	}
	s.Espionage.Withdraw(vassal)
	s.Courts.Withdraw(vassal)
	s.Wars.Finish(vassal)
	s.Duties.Forget(vassal)
	s.settleDuties(tick)
	s.Market.Touch()
	if err := s.Annals.Record(diplomacy.Annexed{Nation: vassal, By: heir, Tick: tick, Since: list[at].Since}); err != nil {
		return fmt.Errorf("annex nation %d: %w", vassal, err)
	}
	return s.Ledger.Check()
}

// vassalBook shows vision who is whose vassal, and who was annexed.
type vassalBook struct{ state *State }

func (b vassalBook) Vassals() []diplomacy.Vassal          { return b.state.Treaties.Vassals() }
func (b vassalBook) Annexed() iter.Seq[diplomacy.Annexed] { return b.state.Annals.All() }

// Revision needs no more than that of the treaties: each annexation takes one, and signing it ends others.
func (b vassalBook) Revision() uint64 { return b.state.Treaties.PaperRevision() }

var _ diplomacy.Realm = realm{}
