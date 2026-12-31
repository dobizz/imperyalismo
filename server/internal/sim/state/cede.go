package state

import (
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Cedes says whether a command would give away the land of the nation that gives it, or put the nation under another one,
// which can lead to that. It changes nothing, and it is no rule: the match runs such a command like any other. It lets the
// server ask the player before it takes one from an agent, see "Ceding land" in docs/design/mcp-server.md.
//
// gives is certain, and stays true. unsure means that the command names something that does not exist yet but may when the
// command runs, so nobody can say what it would do. If neither is set, the command can never do it, whatever happens before it
// runs: the terms of a proposal never change, its number never comes back, and neither does a revision of a conference.
//
// A command that is not possible for another reason may give any answer. The nation may know all of them.
func (m *Match) Cedes(seat kernel.Seat, payload []byte) (gives, unsure bool) {
	s := m.State()
	nation, ok := s.Nation(seat)
	var command pb.Command
	if !ok || len(payload) > kernel.MaxPayload || proto.Unmarshal(payload, &command) != nil {
		return false, false // It is refused in any match.
	}
	switch c := command.GetIntention().(type) {
	case *pb.Command_ProposeTreaty:
		return submits(c.ProposeTreaty.GetTerms()), false
	case *pb.Command_CounterTreaty:
		return submits(c.CounterTreaty.GetTerms()), false
	case *pb.Command_AcceptTreaty:
		return s.signsAway(nation, c.AcceptTreaty)
	case *pb.Command_AnswerConference:
		if !c.AnswerConference.GetAccept() {
			return false, false
		}
		revision := kernel.Tick(c.AnswerConference.GetRevision())
		now := slices.ContainsFunc(s.Conferences.Sheets(s.World, s.Wars, nation), func(x diplomacy.Sheet) bool {
			return x.Enemy == nation && x.Revision == revision
		})
		return now, !now && revision > m.Tick() // A revision is the tick of the last change.
	case *pb.Command_Resign:
		return true, false
	}
	return false, false
}

// submits reports whether terms make their sender a vassal or a part of the other nation.
func submits(terms []*pb.TreatyTerm) bool {
	return slices.ContainsFunc(terms, func(t *pb.TreatyTerm) bool {
		const sender = pb.TreatySide_TREATY_SIDE_SENDER
		return t.GetVassalage().GetVassal() == sender || t.GetAnnexation().GetVassal() == sender
	})
}

// signsAway is Cedes for the acceptance of a proposal.
func (s *State) signsAway(nation world.NationID, c *pb.AcceptTreaty) (gives, unsure bool) {
	other, ok := s.nationByKey(nation, c.GetNation())
	if !ok || other == nation {
		return false, false // A minor nation that the nation does not know proposes nothing.
	}
	treaty, exists := s.Treaties.Get(nation, other, c.GetNumber())
	if !exists {
		return false, c.GetNumber() > s.Treaties.LastNumber(nation, other)
	}
	return treaty.Submits(nation), false
}
