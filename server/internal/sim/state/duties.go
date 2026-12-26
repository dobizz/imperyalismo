package state

import (
	"errors"
	"fmt"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about what pacts lead to: the notice before a war, and the calls to arms when one starts. See "Pacts and
// alliances" in docs/design/gameplay.md.
//
// A chain of calls always ends. Calls are made only when a war starts, and nobody who is at war with the enemy already
// is called, so each call that is joined adds a war between two nations that had none. There are only so many pairs.

// answerCall joins the war of a partner that called, or refuses to.
type answerCall struct {
	caller, enemy string
	join          bool
}

func decodeAnswerCall(m *pb.AnswerCall) (order, error) {
	if m.GetCaller() == "" || m.GetEnemy() == "" {
		return nil, errors.New("the command does not name the caller and the enemy")
	}
	return answerCall{m.GetCaller(), m.GetEnemy(), m.GetJoin()}, nil
}

// owns gives the same answer whenever there is no such call, whether or not the nations exist.
func (o answerCall) owns(s *State, nation world.NationID) bool {
	caller, _ := s.nationByKey(nation, o.caller)
	enemy, _ := s.nationByKey(nation, o.enemy) // Nobody has a call of or against nation 0.
	return s.Duties.Called(caller, nation, enemy)
}

func (o answerCall) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if o.join && s.out(nation) {
		return kernel.NotAble, nil
	}
	caller, _ := s.nationByKey(nation, o.caller)
	enemy, _ := s.nationByKey(nation, o.enemy)
	call, _ := s.Duties.Take(caller, nation, enemy) // See owns.
	if !o.join {
		return kernel.Accepted, s.refuse(tick, call)
	}
	if err := s.Relations.Record(diplomacy.CallHonoured, nation, caller); err != nil {
		return 0, err
	}
	return kernel.Accepted, s.openWar(tick, nation, enemy, caller)
}

// out reports whether a nation has lost the game, or does so at the end of the tick because it is bankrupt.
func (s *State) out(nation world.NationID) bool {
	_, lost := s.Roll.Fall(nation)
	return lost || s.Economy.Finances(s.Ledger, nation).Stage == economy.Bankrupt
}

// openWar starts a war that may be declared, or gives notice of it if the nation owes that to the other one. The
// caller is the partner whose call the nation joins, or 0.
func (s *State) openWar(tick kernel.Tick, nation, other, caller world.NationID) error {
	start, later := s.Treaties.NoticeUntil(tick, nation, other)
	if !later {
		return s.startWar(tick, nation, other, caller != 0)
	}
	if err := s.Treaties.GiveNotice(tick, s.Ledger, s.Relations, nation, other); err != nil {
		return fmt.Errorf("notice of war: %w", err)
	}
	s.Duties.Notify(nation, other, start, caller)
	s.settleDuties(tick)
	s.Market.Touch() // The treaty may have closed trade.
	return nil
}

// settleDuties drops the notices and calls that have lost their ground. Call it after whatever ends a pact or changes a
// war.
func (s *State) settleDuties(tick kernel.Tick) { s.Duties.Settle(tick, s.Wars, s.Treaties) }

// callPartners calls the partners of both sides to a war that has just started: first those of the defender and then
// those of the aggressor, each in the order of their IDs.
func (s *State) callPartners(tick kernel.Tick, aggressor, defender world.NationID, caused bool) {
	s.call(tick, defender, aggressor, false, true)
	s.call(tick, aggressor, defender, true, caused)
}

// call asks the nations that answer the caller to join a war, see [diplomacy.Treaties.Answers]. A call for a vassal
// always binds its overlord, whatever pact that has with the enemy. Nobody is called that could not declare it: who
// is at war with the enemy already or has a truce with it. A pact and a war exclude each other, so nobody at war with
// the caller is called.
func (s *State) call(tick kernel.Tick, caller, enemy world.NationID, aggressor, binding bool) {
	for n := range s.World.Players() {
		// The call would tell a nation that a minor one exists.
		if s.World.IsMinor(enemy) && !s.Courts.Met(n.ID, enemy) {
			continue
		}
		if !s.Treaties.Answers(caller, n.ID, aggressor) || s.Wars.MayDeclare(tick, n.ID, enemy) != nil || s.out(n.ID) {
			continue
		}
		torn := s.Treaties.Pact(n.ID, enemy) != diplomacy.NoPact
		s.Duties.Call(tick, caller, n.ID, enemy, binding && (!torn || s.Treaties.Overlord(caller) == n.ID))
	}
}

// refuse ends a call that nobody joins. If it binds, that costs relation and reputation, and the pact or the
// vassal.
func (s *State) refuse(tick kernel.Tick, call diplomacy.Call) error {
	if !call.Binding {
		return nil
	}
	if err := s.Relations.Record(diplomacy.CallRefused, call.Called, call.Caller); err != nil {
		return err
	}
	if err := s.Treaties.Refuse(tick, s.Relations, call.Called, call.Caller); err != nil {
		return fmt.Errorf("refuse a call: %w", err)
	}
	s.settleDuties(tick)
	return nil
}

// runDuties starts the wars whose notice is over, takes silence for a refusal, and then ends the peace conferences whose
// time is over.
func runDuties(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	for {
		notice, ok := s.Duties.DueNotice(tick)
		if !ok {
			break
		}
		// A truce or a pact would have ended the notice.
		if s.out(notice.Nation) {
			continue
		}
		if err := s.startWar(tick, notice.Nation, notice.Other, notice.Defends()); err != nil {
			return err
		}
	}
	for {
		call, ok := s.Duties.DueCall(tick)
		if !ok {
			return s.runConferences(tick)
		}
		if err := s.refuse(tick, call); err != nil {
			return err
		}
	}
}

// dutyBook shows vision the pacts, notices and calls.
type dutyBook struct{ state *State }

func (b dutyBook) Bonds(nation world.NationID) []diplomacy.Bond {
	return b.state.Treaties.Bonds(nation)
}

func (b dutyBook) Notices(nation world.NationID) []diplomacy.Notice {
	return b.state.Duties.Notices(nation)
}

func (b dutyBook) Calls(nation world.NationID) []diplomacy.Call { return b.state.Duties.Calls(nation) }

// Revision is a sum of two numbers that only grow.
func (b dutyBook) Revision() uint64 { return b.state.Treaties.Revision() + b.state.Duties.Revision() }
