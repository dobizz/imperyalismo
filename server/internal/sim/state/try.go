package state

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// ErrNotTried reports a kind of command that cannot be tried. It is a mistake of the program and not of the player.
var ErrNotTried = errors.New("this kind of command cannot be tried")

// canBeTried lists the commands that a player may try as often as the limits allow. Their results follow from what the player
// sees or knows. Before a kind is added here, make sure of that, and add it to TestTryTellsNothingHidden or
// TestTryOrdersOfWarAndPeace: a command that is given leaves a trace and has a price, and one that is tried does not.
//
// setDemands is not here. Its result tells what a province costs, and so where the capital of the enemy is now, which others
// can learn only by demands that all who take part see.
func canBeTried(o order) bool {
	switch o.(type) {
	case queueBuilding, moveConstruction, cancelConstruction, trainWorkers, prospect, cancelProspecting,
		postOffer, cancelOffer, queueResearch, moveResearch, cancelResearch,
		moveUnits, stopUnits, attackUnit, patrolUnits, guardUnits, setStance, embarkUnits, disembarkShips,
		recruitUnit, moveRecruitment, cancelRecruitment, disbandUnit,
		treatyOrder, declareWar, answerCall, openConference, answerConference,
		putRule, moveRule, removeRule:
		return true
	}
	return false
}

// Try finds out what would become of a command from a seat if it ran in the next tick, before anything else happens. It copies
// what that needs. The slow part is left to run, which may be called once, in another goroutine, while the match goes on. ok
// is false for a seat without a nation.
//
// The command runs on the copy with the same code as in the match, so the result is the one that it would have there, and
// nothing of it can reach the match. An error must not be shown to the player.
func (m *Match) Try(seat kernel.Seat, payload []byte) (run func() (kernel.Result, error), ok bool, err error) {
	s := m.State()
	nation, ok := s.Nation(seat)
	if !ok {
		return nil, false, nil
	}
	is := func(r kernel.Result) (func() (kernel.Result, error), bool, error) {
		return func() (kernel.Result, error) { return r, nil }, true, nil
	}
	if len(payload) > kernel.MaxPayload {
		return is(kernel.Malformed)
	}
	o, err := decode(payload)
	if err != nil {
		return is(kernel.Malformed)
	}
	if !canBeTried(o) {
		return nil, true, fmt.Errorf("%w: %T", ErrNotTried, o)
	}
	if !mayOrder(s, seat, o) { // Then nothing has to be copied.
		return is(kernel.InvalidTarget)
	}
	data, err := kernel.Encode(s)
	if err != nil {
		return nil, true, fmt.Errorf("try: %w", err)
	}
	set, memory, tick, atWar := s.World.Content(), m.vision.Vision().AppendMemoryOf(nil, nation), m.Tick()+1, s.atWar
	return func() (kernel.Result, error) {
		copied, err := open(set, data, memory)
		if err != nil {
			return 0, fmt.Errorf("try: %w", err)
		}
		copied.atWar = atWar
		result, err := o.apply(copied, tick, nil, nation)
		if err != nil {
			return 0, fmt.Errorf("try: %w", err)
		}
		return result, nil
	}, true, nil
}
