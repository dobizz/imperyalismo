package state

import (
	"errors"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var errPlan = errors.New("the mission has not exactly the targets that it needs")

// spyMatch returns the parts of the match that spies act on.
func (s *State) spyMatch() espionage.Match {
	return espionage.Match{World: s.World, Ledger: s.Ledger, Economy: s.Economy, Relations: s.Relations, Tech: s.Tech, Wars: s.Wars}
}

type recruitSpy struct{}

func (recruitSpy) owns(*State, world.NationID) bool { return true }

func (recruitSpy) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Espionage.Recruit(s.spyMatch(), nation)
}

type sendSpy struct {
	spy     uint32
	mission espionage.Mission
	// nation and technology are set for Steal, and province for Scout and Sabotage.
	nation, province string
	technology       content.TechRef
}

func decodeSendSpy(m *pb.SendSpy) (order, error) {
	if m.GetSpy() == 0 {
		return nil, errMissing
	}
	o := sendSpy{
		spy: m.GetSpy(), nation: m.GetNation(), province: m.GetProvince(), technology: content.TechRef(m.GetTechnology()),
	}
	var theft, place bool // What it needs.
	switch m.GetMission() {
	case pb.SpyMission_SPY_MISSION_SCOUT:
		o.mission, place = espionage.Scout, true
	case pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY:
		o.mission, theft = espionage.Steal, true
	case pb.SpyMission_SPY_MISSION_SABOTAGE:
		o.mission, place = espionage.Sabotage, true
	case pb.SpyMission_SPY_MISSION_COUNTER_SPY:
		o.mission = espionage.Counter
	default:
		return nil, errPlan
	}
	if (o.nation != "") != theft || (o.technology != "") != theft || (o.province != "") != place {
		return nil, errPlan
	}
	return o, nil
}

// owns gives the same answer for a nation or a province that does not exist and for one that the nation may not
// know about.
func (o sendSpy) owns(s *State, nation world.NationID) bool {
	_, ok := o.plan(s, nation)
	return ok && s.Espionage.Has(nation, o.spy)
}

// plan finds the targets, and reports whether the nation can name them. It uses only what the nation knows: the
// target of a mission in a province is the nation that owned it when it was last seen.
func (o sendSpy) plan(s *State, nation world.NationID) (espionage.Plan, bool) {
	p := espionage.Plan{Mission: o.mission, Technology: o.technology}
	switch {
	case o.nation != "":
		target, ok := s.playerByKey(o.nation)
		p.Target = target
		return p, ok && target != nation
	case o.province != "":
		for at := range s.World.Provinces() {
			if at.Key == o.province && !at.Sea {
				p.Province = at.ID
				p.Target, _ = s.vision.Vision().KnownOwner(nation, at.ID)
			}
		}
		// It is 0 as well if nobody owned the province, or the nation has never seen it. No spy goes to a minor nation.
		return p, s.World.IsPlayer(p.Target) && p.Target != nation
	}
	return p, true
}

func (o sendSpy) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	plan, _ := o.plan(s, nation)
	return s.Espionage.Send(s.spyMatch(), tick, nation, o.spy, plan)
}

type recallSpy struct{ spy uint32 }

func decodeRecallSpy(m *pb.RecallSpy) (order, error) {
	if m.GetSpy() == 0 {
		return nil, errMissing
	}
	return recallSpy{m.GetSpy()}, nil
}

func (o recallSpy) owns(s *State, nation world.NationID) bool { return s.Espionage.Has(nation, o.spy) }

func (o recallSpy) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Espionage.Recall(nation, o.spy), nil
}

type dismissSpy struct{ spy uint32 }

func decodeDismissSpy(m *pb.DismissSpy) (order, error) {
	if m.GetSpy() == 0 {
		return nil, errMissing
	}
	return dismissSpy{m.GetSpy()}, nil
}

func (o dismissSpy) owns(s *State, nation world.NationID) bool { return s.Espionage.Has(nation, o.spy) }

func (o dismissSpy) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	s.Espionage.Dismiss(nation, o.spy)
	return kernel.Accepted, nil
}
