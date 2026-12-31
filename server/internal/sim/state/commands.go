package state

import (
	"errors"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var errNoKind = errors.New("the command has no known kind")

// order is a decoded command. Each kind of command is one type.
type order interface {
	// owns reports whether everything that the order is about exists and belongs to the nation.
	owns(s *State, nation world.NationID) bool
	// apply carries the order out. If the result is not Accepted, it must have changed nothing. An error
	// means that the state can no longer be trusted.
	apply(s *State, tick kernel.Tick, random *kernel.Stream, nation world.NationID) (kernel.Result, error)
}

// decoder reads the payload of a command, which can be any bytes. It must refuse what makes no sense in
// any world.
type decoder func(payload []byte) (order, error)

// decode reads a Command of the protocol.
func decode(payload []byte) (order, error) {
	var command pb.Command
	if err := proto.Unmarshal(payload, &command); err != nil {
		return nil, err
	}
	switch m := command.GetIntention().(type) {
	case *pb.Command_ProposeTreaty:
		return decodePropose(m.ProposeTreaty)
	case *pb.Command_CounterTreaty:
		return decodeCounter(m.CounterTreaty)
	case *pb.Command_AcceptTreaty:
		return decodeAccept(m.AcceptTreaty)
	case *pb.Command_CloseTreatyProposal:
		return decodeClose(m.CloseTreatyProposal)
	case *pb.Command_BreakTreaty:
		return decodeBreak(m.BreakTreaty)
	case *pb.Command_DeclareWar:
		return decodeDeclareWar(m.DeclareWar)
	case *pb.Command_AnswerCall:
		return decodeAnswerCall(m.AnswerCall)
	case *pb.Command_ReleaseVassal:
		return decodeReleaseVassal(m.ReleaseVassal)
	case *pb.Command_Resign:
		return resign{}, nil
	case *pb.Command_SubsidizeMinorNation:
		return decodeSubsidize(m.SubsidizeMinorNation)
	case *pb.Command_OpenConference:
		return decodeOpenConference(m.OpenConference)
	case *pb.Command_SetDemands:
		return decodeSetDemands(m.SetDemands)
	case *pb.Command_AnswerConference:
		return answerConference{m.AnswerConference.GetAccept(), kernel.Tick(m.AnswerConference.GetRevision())}, nil
	case *pb.Command_ProposeResolution:
		return decodeProposeResolution(m.ProposeResolution)
	case *pb.Command_WithdrawResolution:
		return withdrawResolution{}, nil
	case *pb.Command_CastVote:
		return castVote{int64(m.CastVote.GetSession()), m.CastVote.GetFavour()}, nil
	case *pb.Command_ChooseEvent:
		return decodeChooseEvent(m.ChooseEvent)
	case *pb.Command_QueueBuilding:
		return decodeQueueBuilding(m.QueueBuilding)
	case *pb.Command_MoveConstruction:
		return decodeMoveConstruction(m.MoveConstruction)
	case *pb.Command_CancelConstruction:
		return decodeCancelConstruction(m.CancelConstruction)
	case *pb.Command_TrainWorkers:
		return decodeTrainWorkers(m.TrainWorkers)
	case *pb.Command_ProspectProvince:
		return decodeProspect(m.ProspectProvince)
	case *pb.Command_CancelProspecting:
		return decodeCancelProspecting(m.CancelProspecting)
	case *pb.Command_MoveCapital:
		return decodeMoveCapital(m.MoveCapital)
	case *pb.Command_CancelCapitalMove:
		return cancelCapitalMove{}, nil
	case *pb.Command_PostOffer:
		return decodePostOffer(m.PostOffer)
	case *pb.Command_CancelOffer:
		return decodeCancelOffer(m.CancelOffer)
	case *pb.Command_SetTariff:
		return decodeSetTariff(m.SetTariff)
	case *pb.Command_SetEmbargo:
		return decodeSetEmbargo(m.SetEmbargo)
	case *pb.Command_RecruitUnit:
		return decodeRecruitUnit(m.RecruitUnit)
	case *pb.Command_MoveRecruitment:
		return decodeMoveRecruitment(m.MoveRecruitment)
	case *pb.Command_CancelRecruitment:
		return decodeCancelRecruitment(m.CancelRecruitment)
	case *pb.Command_DisbandUnit:
		return decodeDisbandUnit(m.DisbandUnit)
	case *pb.Command_MoveUnits:
		return decodeMoveUnits(m.MoveUnits)
	case *pb.Command_StopUnits:
		return decodeStopUnits(m.StopUnits)
	case *pb.Command_AttackUnit:
		return decodeAttackUnit(m.AttackUnit)
	case *pb.Command_PatrolUnits:
		return decodePatrolUnits(m.PatrolUnits)
	case *pb.Command_GuardUnits:
		return decodeGuardUnits(m.GuardUnits)
	case *pb.Command_SetStance:
		return decodeSetStance(m.SetStance)
	case *pb.Command_EmbarkUnits:
		return decodeEmbarkUnits(m.EmbarkUnits)
	case *pb.Command_DisembarkShips:
		return decodeDisembarkShips(m.DisembarkShips)
	case *pb.Command_QueueResearch:
		return decodeQueueResearch(m.QueueResearch)
	case *pb.Command_MoveResearch:
		return decodeMoveResearch(m.MoveResearch)
	case *pb.Command_CancelResearch:
		return decodeCancelResearch(m.CancelResearch)
	case *pb.Command_RecruitSpy:
		return recruitSpy{}, nil
	case *pb.Command_SendSpy:
		return decodeSendSpy(m.SendSpy)
	case *pb.Command_RecallSpy:
		return decodeRecallSpy(m.RecallSpy)
	case *pb.Command_DismissSpy:
		return decodeDismissSpy(m.DismissSpy)
	case *pb.Command_SetReserve:
		return decodeSetReserve(m.SetReserve)
	case *pb.Command_PutRule:
		return decodePutRule(m.PutRule)
	case *pb.Command_MoveRule:
		return decodeMoveRule(m.MoveRule)
	case *pb.Command_RemoveRule:
		return decodeRemoveRule(m.RemoveRule)
	}
	return nil, errNoKind
}

func newQueue(decode decoder) (*queue, error) {
	return kernel.NewQueue(kernel.Rules[*State, order]{
		Decode: decode,
		Owns:   mayOrder,
		Apply: func(s *State, tick kernel.Tick, random *kernel.Stream, seat kernel.Seat, o order) (kernel.Result, error) {
			nation, _ := s.Nation(seat)
			return o.apply(s, tick, random, nation)
		},
	})
}

// mayOrder reports whether the nation of a seat still plays, and everything that an order is about exists and belongs to it.
func mayOrder(s *State, seat kernel.Seat, o order) bool {
	nation, ok := s.Nation(seat)
	_, over := s.Roll.Over()
	return ok && !over && !s.Roll.Resigning(nation) && o.owns(s, nation)
}
