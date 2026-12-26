package state

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is how nations lose the game, and what becomes of them. See "Elimination" in docs/design/gameplay.md. Package
// victory decides who loses and who wins.

// resign gives up the match.
type resign struct{}

func (resign) owns(*State, world.NationID) bool { return true }

func (resign) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	s.Roll.Resign(nation)
	return kernel.Accepted, nil
}

// liquidate sells the goods of the nations that are bankrupt now. Those whose debt that pays go on.
func (s *State) liquidate() error {
	for _, nation := range s.Economy.Bankrupts() {
		// What is set aside for its offers can be sold too.
		if err := s.Market.CancelAll(s.Ledger, nation); err != nil {
			return fmt.Errorf("liquidation of nation %d: offers: %w", nation, err)
		}
		if _, err := s.Economy.Liquidate(s.Ledger, nation, s.Market.Worth); err != nil {
			return err
		}
	}
	return nil
}

// runEnd ends the tick. The Congress votes only once it is known who is still in the game, and not after the match. The time
// is up only after all of that, so everything that happened in the last tick counts.
func runEnd(s *State, tick kernel.Tick, random *kernel.Stream) error {
	if err := runVictory(s, tick, random); err != nil {
		return err
	}
	if _, over := s.Roll.Over(); over {
		return nil
	}
	s.Congress.Run(tick, s.Relations, s.delegates())
	if o, ok := s.Congress.Last(); ok && o.Tick == tick && o.Verdict == diplomacy.Adopted {
		s.Archive.Adopt(tick, o.Resolution)
	}
	return s.runTime(tick)
}

// runVictory ends the tick for those that have lost in it. All of them lose together, so the order in which that is
// carried out changes nothing for the others.
func runVictory(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	if _, over := s.Roll.Over(); over {
		return nil
	}
	falls := s.Roll.Judge(tick, s.standings(tick))
	for _, f := range falls {
		if err := s.fall(tick, f.Nation); err != nil {
			return fmt.Errorf("fall of nation %d: %w", f.Nation, err)
		}
	}
	if len(falls) == 0 {
		return nil
	}
	return s.Ledger.Check()
}

// standings returns how the nations stand that are still in the game, by ID.
func (s *State) standings(tick kernel.Tick) []victory.Standing {
	lands := map[world.NationID]int{} // For lookup only.
	for p := range s.World.Provinces() {
		lands[p.Owner]++
	}
	// A match from before there was liquidation can have bankrupt nations. They get theirs in the next economy tick.
	due := tick%kernel.Tick(kernel.Economy) == 0
	var list []victory.Standing
	for n := range s.World.Seated() {
		if _, lost := s.Roll.Fall(n.ID); lost {
			continue
		}
		reputation, _ := s.Relations.Reputation(n.ID)
		list = append(list, victory.Standing{
			Nation: n.ID, Provinces: lands[n.ID], Reputation: reputation, Annexed: s.Annals.Has(n.ID), Resigned: s.Roll.Resigning(n.ID),
			Bankrupt: due && s.Economy.Finances(s.Ledger, n.ID).Stage == economy.Bankrupt,
		})
	}
	return list
}

// fall ends all that a nation has begun and that needs a player. If it has land, it goes on as a minor nation with its
// provinces, money and goods. Otherwise nothing is left of it, and nobody gets what it still had.
//
// An error stops the match, so nothing is ever left half done.
func (s *State) fall(tick kernel.Tick, nation world.NationID) error {
	var lands []world.ProvinceID
	for p := range s.World.Provinces() {
		if p.Owner == nation {
			lands = append(lands, p.ID)
		}
	}
	// First all that gives something back to it.
	s.Standing.Clear(nation)
	if err := s.Market.CancelAll(s.Ledger, nation); err != nil {
		return fmt.Errorf("offers: %w", err)
	}
	if err := s.Treaties.Dissolve(s.Ledger, nation); err != nil {
		return fmt.Errorf("treaties: %w", err)
	}
	for _, id := range lands { // What is under way in its provinces ends like in one that nobody owns.
		if err := s.Military.HandOver(s.Economy, s.Ledger, id); err != nil {
			return fmt.Errorf("recruits of province %d: %w", id, err)
		}
		if err := s.Economy.HandOver(s.Ledger, id, 0, tick); err != nil {
			return fmt.Errorf("province %d: %w", id, err)
		}
	}
	if err := s.Economy.Close(nation); err != nil {
		return err
	}
	if err := s.Military.Dismiss(s.World, nation); err != nil {
		return fmt.Errorf("units: %w", err)
	}
	s.Military.EndSiegesBy(nation)
	for _, id := range s.World.Occupied() {
		if p, _ := s.World.Province(id); p.Occupier == nation {
			if err := s.World.Occupy(id, 0, 0); err != nil {
				return err
			}
		}
	}
	s.Tech.Stop(nation)
	s.Espionage.Withdraw(nation)
	s.Courts.Withdraw(nation)
	s.Duties.Forget(nation)
	s.Congress.Forget(tick, nation)
	if len(lands) == 0 {
		s.Wars.Finish(nation)
	} else if err := s.becomeMinor(tick, nation, lands); err != nil {
		return err
	}
	s.settleDuties(tick)
	s.Conferences.Update(tick, s.World, s.Wars, s.out)
	s.Market.Touch()
	return nil
}

// becomeMinor makes a nation that has lost a minor one, with a garrison like any other. The wars that others have with it
// go on, so that nobody loses what it has fought for.
func (s *State) becomeMinor(tick kernel.Tick, nation world.NationID, lands []world.ProvinceID) error {
	if err := s.World.Fall(nation); err != nil {
		return err
	}
	s.Market.Fall(nation)
	s.Courts.Fall(nation, lands, s.Wars.AtWar)
	units, _ := s.Courts.Garrison(nation)
	for range units {
		if err := s.station(nation); err != nil {
			return fmt.Errorf("garrison: %w", err)
		}
	}
	var enemies []world.NationID
	for w := range s.Wars.All() { // Minor nations have no quarrel with each other.
		switch {
		case w.Aggressor == nation && s.World.IsMinor(w.Defender):
			enemies = append(enemies, w.Defender)
		case w.Defender == nation && s.World.IsMinor(w.Aggressor):
			enemies = append(enemies, w.Aggressor)
		}
	}
	for _, enemy := range enemies {
		if err := s.Wars.End(tick, nation, enemy); err != nil {
			return err
		}
		if err := s.settlePeace(nation, enemy); err != nil {
			return err
		}
	}
	return nil
}

// checkRoll checks that those who lost have nothing left that needs a player.
func (s *State) checkRoll() error {
	if err := s.Roll.Validate(s.World); err != nil {
		return err
	}
	for n := range s.World.Seated() {
		if _, lost := s.Roll.Fall(n.ID); lost == s.Economy.Has(n.ID) {
			return errors.New("the economy of a nation does not fit whether it has lost")
		}
	}
	return nil
}
