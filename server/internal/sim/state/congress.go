package state

import (
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about the Congress: its commands, and what a resolution does. See "Congress" in docs/design/gameplay.md.
// Package diplomacy has the rules of the vote.

// plays reports whether a nation has a seat and is still in the game.
func (s *State) plays(nation world.NationID) bool {
	_, lost := s.Roll.Fall(nation)
	return s.World.IsPlayer(nation) && !lost
}

// delegates returns the nations that vote, by ID.
func (s *State) delegates() []world.NationID {
	var list []world.NationID
	for n := range s.World.Seated() {
		if s.plays(n.ID) {
			list = append(list, n.ID)
		}
	}
	return list
}

// enforceCongress carries out what the Congress decided in the tick before.
func (s *State) enforceCongress(tick kernel.Tick) error {
	condemned, changed := s.Congress.Enforce(tick)
	if !changed {
		return nil
	}
	s.Market.Touch() // An embargo may have begun or ended.
	if condemned == 0 {
		return nil
	}
	return s.Relations.Condemn(condemned)
}

// claims returns the provinces that a nation can ask a Congress to give back, as far as it knows. A holder without a seat
// has no part in a Congress.
func (s *State) claims(nation world.NationID) []diplomacy.Claim {
	list := s.Wars.Claims(nation, func(id world.ProvinceID) (world.NationID, bool) {
		return s.vision.Vision().KnownOwner(nation, id)
	})
	return slices.DeleteFunc(list, func(c diplomacy.Claim) bool { return !s.plays(c.Holder) })
}

type proposeResolution struct {
	kind             diplomacy.ResolutionKind
	target, province string
}

func decodeProposeResolution(m *pb.ProposeResolution) (order, error) {
	o := proposeResolution{target: m.GetNation(), province: m.GetProvince()}
	switch m.GetKind() {
	case pb.ResolutionKind_RESOLUTION_KIND_EMBARGO:
		o.kind = diplomacy.EmbargoResolution
	case pb.ResolutionKind_RESOLUTION_KIND_CLAIM:
		o.kind = diplomacy.ClaimResolution
	case pb.ResolutionKind_RESOLUTION_KIND_CONDEMNATION:
		o.kind = diplomacy.CondemnResolution
	default:
		return nil, errors.New("the resolution has no known kind")
	}
	if claim := o.kind == diplomacy.ClaimResolution; claim != (o.province != "") || claim == (o.target != "") {
		return nil, errors.New("a claim names a province, and any other resolution a nation")
	}
	return o, nil
}

// resolution returns what the order asks for, and whether its nation may. All that a nation has no claim to is the same.
func (o proposeResolution) resolution(s *State, nation world.NationID) (diplomacy.Resolution, bool) {
	r := diplomacy.Resolution{Kind: o.kind, Proposer: nation}
	if o.kind != diplomacy.ClaimResolution {
		target, _ := s.playerByKey(o.target)
		r.Target = target
		return r, target != nation && s.plays(target)
	}
	id, _ := ownProvince(s, nation, o.province)
	for _, c := range s.claims(nation) {
		if c.Province == id {
			r.Target, r.Province = c.Holder, id
			return r, true
		}
	}
	return r, false
}

func (o proposeResolution) owns(s *State, nation world.NationID) bool {
	_, ok := o.resolution(s, nation)
	return ok
}

func (o proposeResolution) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if s.out(nation) {
		return kernel.NotAble, nil
	}
	r, _ := o.resolution(s, nation) // See owns.
	return congressResult(s.Congress.Propose(tick, r)), nil
}

type withdrawResolution struct{}

func (withdrawResolution) owns(*State, world.NationID) bool { return true }

func (withdrawResolution) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return congressResult(s.Congress.Withdraw(nation)), nil
}

type castVote struct {
	session int64
	favour  bool
}

func (castVote) owns(*State, world.NationID) bool { return true }

func (o castVote) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if s.out(nation) {
		return kernel.NotAble, nil
	}
	return congressResult(s.Congress.Cast(tick, o.session, nation, o.favour)), nil
}

func congressResult(err error) kernel.Result {
	if err != nil {
		return kernel.NotAble
	}
	return kernel.Accepted
}

// congressBook shows vision the Congress.
type congressBook struct{ state *State }

func (b congressBook) Agenda(tick kernel.Tick) diplomacy.Agenda {
	return b.state.Congress.Agenda(tick, b.state.Relations, b.state.delegates())
}

func (b congressBook) Ballot(nation world.NationID) (favour, cast bool) {
	return b.state.Congress.Ballot(nation)
}

func (b congressBook) Silence(nation world.NationID) bool {
	return b.state.Congress.Silence(b.state.Relations, nation)
}

func (b congressBook) Claims(nation world.NationID) []diplomacy.Claim { return b.state.claims(nation) }

// Revision is a sum of two numbers that only grow. The votes follow from the reputations.
func (b congressBook) Revision() uint64 {
	return b.state.Congress.Revision() + b.state.Relations.Revision()
}
