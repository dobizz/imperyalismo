package state

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

type queueResearch struct{ tech content.TechRef }

func decodeQueueResearch(m *pb.QueueResearch) (order, error) {
	if m.GetTechnology() == "" {
		return nil, errMissing
	}
	return queueResearch{content.TechRef(m.GetTechnology())}, nil
}

// owns is true for a technology that does not exist, because all technologies are public. See Queue.
func (queueResearch) owns(*State, world.NationID) bool { return true }

func (o queueResearch) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Tech.Queue(nation, o.tech), nil
}

type moveResearch struct {
	tech     content.TechRef
	position uint32
}

func decodeMoveResearch(m *pb.MoveResearch) (order, error) {
	if m.GetTechnology() == "" {
		return nil, errMissing
	}
	return moveResearch{content.TechRef(m.GetTechnology()), m.GetPosition()}, nil
}

func (o moveResearch) owns(s *State, nation world.NationID) bool {
	return s.Tech.Queued(nation, o.tech)
}

func (o moveResearch) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	s.Tech.Move(nation, o.tech, int(o.position))
	return kernel.Accepted, nil
}

type cancelResearch struct{ tech content.TechRef }

func decodeCancelResearch(m *pb.CancelResearch) (order, error) {
	if m.GetTechnology() == "" {
		return nil, errMissing
	}
	return cancelResearch{content.TechRef(m.GetTechnology())}, nil
}

func (o cancelResearch) owns(s *State, nation world.NationID) bool {
	return s.Tech.Queued(nation, o.tech)
}

func (o cancelResearch) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	s.Tech.Cancel(nation, o.tech)
	return kernel.Accepted, nil
}
