package state

import (
	"errors"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/events"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// eventOrder answers an event that waits for a choice of the nation.
type eventOrder struct{ event, choice string }

func decodeChooseEvent(m *pb.ChooseEvent) (order, error) {
	if m.GetEvent() == "" || m.GetChoice() == "" {
		return nil, errors.New("the command names no event or no choice")
	}
	return eventOrder{m.GetEvent(), m.GetChoice()}, nil
}

// owns leaves the check to apply, which knows the tick. It gives the same answer for an event that has not
// happened and for one that asks another nation.
func (eventOrder) owns(*State, world.NationID) bool { return true }

func (o eventOrder) apply(
	s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID,
) (kernel.Result, error) {
	err := s.Events.Choose(s.eventMatch(), tick, nation, o.event, o.choice)
	if errors.Is(err, events.ErrNoChoice) {
		return kernel.InvalidTarget, nil
	}
	return kernel.Accepted, err
}

// eventBook shows vision the historical events, each nation only those that it may know of.
type eventBook struct{ state *State }

func (b eventBook) Questions(nation world.NationID) []events.Question {
	return b.state.Events.Questions(b.state.eventMatch(), nation)
}

func (b eventBook) Happened(nation world.NationID) []events.Occurrence {
	return b.state.Events.Happened(b.state.eventMatch(), nation)
}

func (b eventBook) Revision() uint64 { return b.state.Events.Revision() }

func (s *State) eventMatch() events.Match {
	return events.Match{
		World: s.World, Ledger: s.Ledger, Relations: s.Relations, Calendar: s.Calendar,
		AddUnit: func(owner world.NationID, unitType string, at world.Hex) (world.UnitID, error) {
			return s.Military.AddUnit(s.World, owner, unitType, at)
		},
	}
}
