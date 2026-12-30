package planner

import (
	"maps"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	firstPause   = 10      // Minutes for which an order is not repeated after it was refused.
	longestPause = 24 * 60 // The pause doubles with each refusal up to this.
)

// memory is what the planner remembers between decisions. All of it may be lost: then the planner asks for
// something once more that was refused, and that is all.
type memory struct {
	minute  int64 // That of the last decision.
	refused map[string]refusal
	// posted is the minute in which an offer was last posted, by good.
	posted map[string]int64
	// foreign holds the offers that a caretaker has found and not posted. It is nil before the first look.
	foreign map[uint64]bool
	// repairing is set while a caretaker works off a debt.
	repairing bool

	// atlas saves working out ways again.
	atlas atlas
	// sent is the last order to each unit, by its ID in the view.
	sent map[uint64]sent
	// alarm is when a town was last threatened and defended, by province.
	alarm     map[string]int64
	campaigns []campaign
	// scouted is the minute at which a spy last set out for a province.
	scouted map[string]int64
	// scout is the unit that looks for the towns of others.
	scout uint64

	dealings
}

type refusal struct{ until, pause int64 }

func newMemory(seed uint64) memory {
	return memory{dealings: newDealings(seed), minute: -1, refused: map[string]refusal{}, posted: map[string]int64{}, sent: map[uint64]sent{}, alarm: map[string]int64{}, scouted: map[string]int64{}}
}

// learn takes the results of earlier commands.
func (m *memory) learn(results []bots.Result, minute int64) {
	for _, r := range results {
		key := orderKey(r.Command)
		if m.retry(r) {
			continue
		}
		switch r.Result.GetCode() {
		case pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED:
			delete(m.refused, key)
		case pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED: // Nothing is wrong with the order.
		default:
			m.pause(key, minute)
		}
	}
}

// retry reports whether an order to units may simply be given again: nothing is wrong with it if one of them fell
// before it arrived. The other units then need another one at once.
func (m *memory) retry(r bots.Result) bool {
	move := r.Command.GetMoveUnits()
	if move == nil || r.Result.GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
		return false
	}
	for _, id := range move.GetUnits() {
		delete(m.sent, id)
	}
	return r.Result.GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET
}

func (m *memory) pause(key string, minute int64) {
	pause := min(max(firstPause, 2*m.refused[key].pause), longestPause)
	m.refused[key] = refusal{minute + pause, pause}
}

// allows reports whether an order may be given now.
func (m *memory) allows(key string, minute int64) bool { return minute >= m.refused[key].until }

// orderKey names what a command asks for. Orders that would be refused for the same reason share a name.
func orderKey(c *pb.Command) string {
	switch o := c.GetIntention().(type) {
	case *pb.Command_QueueBuilding:
		return buildKey(o.QueueBuilding.GetProvince(), o.QueueBuilding.GetBuilding(), o.QueueBuilding.GetGood())
	case *pb.Command_PostOffer:
		if o.PostOffer.GetSide() == pb.OfferSide_OFFER_SIDE_BUY {
			return buyKey // A debt, such as a loan in default, stops all of them.
		}
		return "sell " + o.PostOffer.GetGood()
	case *pb.Command_QueueResearch:
		return "research " + o.QueueResearch.GetTechnology()
	case *pb.Command_ProspectProvince:
		return "survey " + o.ProspectProvince.GetProvince()
	case *pb.Command_TrainWorkers:
		return "train " + o.TrainWorkers.GetProvince()
	case *pb.Command_RecruitUnit:
		return recruitKey(o.RecruitUnit.GetProvince())
	case *pb.Command_CancelRecruitment:
		return "dismiss " + o.CancelRecruitment.GetProvince()
	case *pb.Command_DisbandUnit:
		return "disband"
	case *pb.Command_DeclareWar:
		return "declare " + o.DeclareWar.GetNation()
	case *pb.Command_MoveUnits:
		return "march " + placeAt(o.MoveUnits.GetColumn(), o.MoveUnits.GetRow()).key()
	case *pb.Command_ProposeTreaty:
		return "propose " + o.ProposeTreaty.GetNation()
	case *pb.Command_CounterTreaty: // If it is refused, the nation signs or declines instead.
		return "propose " + o.CounterTreaty.GetNation()
	case *pb.Command_AcceptTreaty:
		return "sign " + treatyKey(o.AcceptTreaty.GetNation(), o.AcceptTreaty.GetNumber())
	case *pb.Command_CloseTreatyProposal:
		return "close " + treatyKey(o.CloseTreatyProposal.GetNation(), o.CloseTreatyProposal.GetNumber())
	case *pb.Command_AnswerCall:
		return "call " + o.AnswerCall.GetCaller() + " " + o.AnswerCall.GetEnemy()
	case *pb.Command_OpenConference:
		return "open " + o.OpenConference.GetNation()
	case *pb.Command_SetDemands:
		return "demand " + o.SetDemands.GetNation()
	case *pb.Command_AnswerConference:
		return "conference"
	case *pb.Command_CastVote:
		return "vote"
	case *pb.Command_ProposeResolution, *pb.Command_WithdrawResolution:
		return "resolution"
	case *pb.Command_ChooseEvent:
		return "event " + o.ChooseEvent.GetEvent()
	case *pb.Command_RecruitSpy:
		return "recruit spy"
	case *pb.Command_SendSpy:
		return "spy " + o.SendSpy.GetNation() + " " + o.SendSpy.GetTechnology() + o.SendSpy.GetProvince()
	case *pb.Command_SubsidizeMinorNation:
		return "court " + o.SubsidizeMinorNation.GetNation()
	}
	return "other"
}

const buyKey = "buy"

func recruitKey(province string) string { return "recruit " + province }

func buildKey(province, building, good string) string {
	return "build " + province + " " + building + " " + good
}

// forget drops what is too old to matter, such as orders to units that are gone.
func (m *memory) forget(tick int64) {
	keep := int64(sameAgain)
	if m.foreign != nil {
		keep = forgetTicks // A caretaker has to know which marches are its own.
	}
	maps.DeleteFunc(m.sent, func(_ uint64, s sent) bool { return tick-s.tick > keep })
	maps.DeleteFunc(m.alarm, func(_ string, at int64) bool { return tick-at > alarmTicks })
}
