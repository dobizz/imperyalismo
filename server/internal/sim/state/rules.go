package state

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid balance")

// maxVision keeps a mistake in the content from slowing down every tick.
const maxVision = 20

// assemble returns a match without a loop, and the systems for the loop. There is one system for each
// slot and cadence, so a new rule often is a step in one that exists.
func assemble(set *content.Set, decode decoder) (*Match, []kernel.System[*State], error) {
	queue, err := newQueue(decode)
	if err != nil {
		return nil, nil, err
	}
	params, err := visionParams(set)
	if err != nil {
		return nil, nil, err
	}
	m := &Match{queue: queue, vision: vision.NewSystem(params)}
	return m, []kernel.System[*State]{
		enforcing(queue.System()),
		{Slot: kernel.SlotOrders, Cadence: kernel.Base, Run: runStanding, NoRandom: true},
		{Slot: kernel.SlotMovement, Cadence: kernel.Base, Run: runMovement, NoRandom: true},
		// Its luck comes from a secret of the match and not from a stream, see military.SetChance.
		{Slot: kernel.SlotCombat, Cadence: kernel.Base, Run: runCombat, NoRandom: true},
		{Slot: kernel.SlotEconomy, Cadence: kernel.Economy, Run: runEconomy},
		{Slot: kernel.SlotEconomy, Cadence: kernel.Governance, Run: runGovernance},
		{Slot: kernel.SlotDiplomacy, Cadence: kernel.Base, Run: runDuties, NoRandom: true},
		{Slot: kernel.SlotDiplomacy, Cadence: kernel.Economy, Run: runTreaties},
		{Slot: kernel.SlotDiplomacy, Cadence: kernel.Governance, Run: runDiplomacy},
		{Slot: kernel.SlotTech, Cadence: kernel.Economy, Run: runTech, NoRandom: true},
		{Slot: kernel.SlotEvents, Cadence: kernel.Economy, Run: runEvents},
		{Slot: kernel.SlotVictory, Cadence: kernel.Base, Run: runEnd, NoRandom: true},
		{Slot: kernel.SlotVictory, Cadence: kernel.Governance, Run: runScores, NoRandom: true},
		seeing(m.vision.Kernel()),
	}, nil
}

// enforcing makes the system of the commands first carry out what a Congress decided in the last tick, so that every
// command of the tick meets it.
func enforcing(system kernel.System[*State]) kernel.System[*State] {
	run := system.Run
	system.Run = func(s *State, tick kernel.Tick, random *kernel.Stream) error {
		if err := s.enforceCongress(tick); err != nil {
			return err
		}
		return run(s, tick, random)
	}
	return system
}

// seeing makes the system of vision, which needs only the world, run on the whole state. What the nations see for the
// first time may be a minor nation.
func seeing(system kernel.System[*world.World]) kernel.System[*State] {
	return kernel.System[*State]{
		Slot: system.Slot, Cadence: system.Cadence, Memory: system.Memory,
		Run: func(s *State, tick kernel.Tick, random *kernel.Stream) error {
			if err := system.Run(s.World, tick, random); err != nil {
				return err
			}
			s.meetMinors()
			return nil
		},
	}
}

// runEconomy ends with proof that nothing appeared from nowhere, so that a mistake stops the match before
// it is saved.
func runEconomy(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	if err := s.Economy.Run(s.World, s.Ledger, tick); err != nil {
		return err
	}
	if err := s.liquidate(); err != nil {
		return err
	}
	if err := s.tradeOfMinors(tick); err != nil {
		return err
	}
	// Before the armies, so that recruits get what trade has left, like buildings.
	if err := s.Market.Run(s.tradeMatch(), tick); err != nil {
		return fmt.Errorf("market: %w", err)
	}
	if err := s.Military.Run(s.World, s.Economy, s.Ledger, s.sight()); err != nil {
		return err
	}
	return s.Ledger.Check()
}

func runMovement(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	return s.Military.Advance(s.World, s.sight(), tick)
}

// runCombat first hands over the provinces that have been occupied long enough. It runs the sieges after the
// fighting, so that who falls no longer besieges. A capital does not move to a town that fell.
func runCombat(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	if err := s.transferOccupied(tick); err != nil {
		return err
	}
	sight := s.sight()
	if err := s.Military.Fight(s.World, sight, tick); err != nil {
		return err
	}
	for _, f := range s.Military.TakeFelled() {
		unit, _ := s.World.Content().Units.Get(f.Type)
		s.Wars.Felled(f.By, f.Owner, kernel.Quantity(unit.Cost.Money))
	}
	if err := s.Military.Besiege(s.World, sight, tick); err != nil {
		return err
	}
	s.Wars.CountTowns(s.World, tick)
	if err := s.Economy.DropLostMoves(s.World, s.Ledger); err != nil {
		return err
	}
	return s.blockade(sight, tick)
}

func runGovernance(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	// Before the interest, of what the taxes of the hour have brought in.
	if err := s.Treaties.Levy(s.Ledger, s.Economy.Taxed); err != nil {
		return err
	}
	err := s.Economy.Govern(s.World, s.Ledger, func(id world.NationID) int64 {
		reputation, _ := s.Relations.Reputation(id)
		return reputation
	})
	if err != nil {
		return err
	}
	for _, id := range s.Economy.Agitate(s.World) {
		if err := s.Cede(id, 0, tick); err != nil {
			return fmt.Errorf("rebellion: %w", err)
		}
	}
	return s.Ledger.Check()
}

func runDiplomacy(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	s.Relations.Drift(tick)
	s.Wars.Prune(tick)
	s.Treaties.Observe(tick, s.figures) // After the treaties of this tick have ended.
	return s.governMinors(tick)
}

// runTreaties also proves that every promise is covered by escrow. The spies come after the treaties, so that a
// technology from a partner counts before one that is stolen.
func runTreaties(s *State, tick kernel.Tick, random *kernel.Stream) error {
	if err := s.Treaties.Run(tick, s.Ledger, s.Relations); err != nil {
		return err
	}
	s.settleDuties(tick) // Some pacts may have ended.
	if err := s.Espionage.Run(s.spyMatch(), tick, random); err != nil {
		return fmt.Errorf("espionage: %w", err)
	}
	return nil
}

// runTech comes after everything else that takes money, so research gets only what is left.
func runTech(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	if err := s.Tech.Run(s.World, s.Economy, s.Ledger, s.Treaties, tick); err != nil {
		return err
	}
	return s.Ledger.Check()
}

func runEvents(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	return s.Events.Run(s.eventMatch(), tick)
}

func visionParams(set *content.Set) (vision.Params, error) {
	var problems []error
	number := func(key string, value int64, ok bool) int {
		if !ok || value < 0 || value > maxVision {
			problems = append(problems, fmt.Errorf("%w: %s must be from 0 to %d hexes", ErrBalance, key, maxVision))
			return 0
		}
		return int(value)
	}
	balance := func(key string) int {
		p, ok := set.Balance.Get(key)
		return number(key, p.Value, ok)
	}
	civilian := balance("vision_civilian")
	units := map[string]int{} // For lookup only.
	for key, u := range set.Units.All() {
		units[key] = civilian
		if u.Class != "" {
			units[key] = number("the vision of "+key, u.Vision, true)
		}
	}
	last, radius := "", units[""] // Units of one type often follow each other, and this is asked for each unit in each tick.
	params := vision.Params{
		Unit: func(u world.Unit) int {
			if u.Type != last {
				last, radius = u.Type, units[u.Type]
			}
			return radius
		},
		Town: balance("vision_town"), Province: balance("vision_province"),
	}
	return params, errors.Join(problems...)
}
