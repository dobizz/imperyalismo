package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Congress says what the nations with a seat vote on.
type Congress interface {
	// Agenda is public.
	Agenda(tick kernel.Tick) diplomacy.Agenda
	// Ballot returns the vote of a nation, which is secret to others until the result, and whether it has voted.
	Ballot(nation world.NationID) (favour, cast bool)
	// Silence returns what counts for a nation that does not vote. It follows from its relations, which are secret to
	// others.
	Silence(nation world.NationID) bool
	// Claims returns what a nation can ask a Congress to recognise, from what it knows.
	Claims(nation world.NationID) []diplomacy.Claim
	// Revision changes whenever one of these does, besides the claims.
	Revision() uint64
}

// readCongress makes the part about the Congress of every view, if something in it has changed. No minor nation has a part
// in it, so there is no name in it that a player may not know.
func (v *Vision) readCongress() {
	if v.books.Congress == nil {
		return
	}
	same := v.congressRevision == v.books.Congress.Revision()+1
	v.congressRevision = v.books.Congress.Revision() + 1
	var public *pb.Congress // Made once for all nations, when one needs it.
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		nation := world.NationID(id) //nolint:gosec // An index.
		claims := v.books.Congress.Claims(nation)
		if same && s.congress != nil && slices.Equal(claims, s.claims) {
			continue
		}
		s.claims = claims
		if public == nil {
			public = v.viewCongress(v.books.Congress.Agenda(v.tick))
		}
		if now := v.ownCongress(nation, public, claims); !proto.Equal(s.congress, now) {
			s.congress = now
		}
	}
}

// viewCongress returns what everybody may know.
//
//nolint:gosec // Ticks have 32 bits for 27 years, and the numbers are small.
func (v *Vision) viewCongress(a diplomacy.Agenda) *pb.Congress {
	c := &pb.Congress{
		Session: uint32(a.Session), VoteTick: uint32(a.Vote), DecideTick: uint32(a.Decide),
		Motion: v.viewResolution(a.Motion), InForce: v.viewResolution(a.InForce), UntilTick: uint32(a.Until),
	}
	for i := range a.Proposals {
		c.Proposals = append(c.Proposals, v.viewResolution(&a.Proposals[i]))
	}
	for _, s := range a.Seats {
		c.Delegates = append(c.Delegates, &pb.Delegate{Nation: v.nationKey(s.Nation), Votes: uint32(s.Weight), Wins: uint32(s.Wins)})
	}
	slices.SortFunc(c.Delegates, func(a, b *pb.Delegate) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	if a.Last == nil {
		return c
	}
	c.Last = &pb.ResolutionResult{
		Session: uint32(a.Last.Session), Resolution: v.viewResolution(&a.Last.Resolution),
		Verdict: pb.ResolutionVerdict(a.Last.Verdict), Tick: uint32(a.Last.Tick), // The numbers are the same.
	}
	for _, x := range a.Last.Votes {
		c.Last.Votes = append(c.Last.Votes, &pb.DelegateVote{Nation: v.nationKey(x.Nation), Votes: uint32(x.Weight), Favour: x.Favour})
	}
	slices.SortFunc(c.Last.Votes, func(a, b *pb.DelegateVote) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	return c
}

func (v *Vision) viewResolution(r *diplomacy.Resolution) *pb.Resolution {
	if r == nil {
		return nil
	}
	return &pb.Resolution{
		Kind:     pb.ResolutionKind(r.Kind), // The numbers are the same.
		Proposer: v.nationKey(r.Proposer), Nation: v.nationKey(r.Target), Province: v.provinceKey(r.Province),
	}
}

// ownCongress adds to what is public what only one nation may know.
func (v *Vision) ownCongress(nation world.NationID, public *pb.Congress, claims []diplomacy.Claim) *pb.Congress {
	c := &pb.Congress{
		Session: public.GetSession(), VoteTick: public.GetVoteTick(), DecideTick: public.GetDecideTick(),
		Proposals: public.GetProposals(), Motion: public.GetMotion(), Delegates: public.GetDelegates(), Last: public.GetLast(),
		InForce: public.GetInForce(), UntilTick: public.GetUntilTick(),
	}
	if m := c.GetMotion(); m != nil {
		own := v.nationKey(nation)
		c.MayVote = own != m.GetProposer() && own != m.GetNation()
		c.SilentFavour = v.books.Congress.Silence(nation)
		if favour, cast := v.books.Congress.Ballot(nation); cast {
			c.Favour = proto.Bool(favour)
		}
	}
	for _, x := range claims {
		c.Claims = append(c.Claims, &pb.CongressClaim{Province: v.provinceKey(x.Province), Nation: v.nationKey(x.Holder)})
	}
	slices.SortFunc(c.Claims, func(a, b *pb.CongressClaim) int { return cmp.Compare(a.GetProvince(), b.GetProvince()) })
	return c
}

// congress writes about the votes, and about what becomes of them.
func (c *chronicle) congress() {
	old, now := c.old.congress, c.now.congress
	if old == now || old == nil || now == nil {
		return
	}
	about := func(kind EntryKind, r *pb.Resolution) About {
		return About{
			Kind: kind, Nation: r.GetNation(), Enemy: r.GetProposer(), Province: r.GetProvince(), Topic: uint8(r.GetKind()), //nolint:gosec // At most 3.
		}
	}
	waits := func(x *pb.Congress) bool { return x.GetMotion() != nil && x.GetMayVote() && x.Favour == nil } //nolint:protogetter // Whether it is there matters.
	vote := now.GetMotion()
	if vote == nil { // There is always a time without a vote between two.
		vote = old.GetMotion()
	}
	c.last(waits(old), waits(now), about(CongressVote, vote))
	if m := now.GetMotion(); old.GetMotion() == nil && m.GetNation() == c.own {
		c.note(about(CongressAccused, m))
	}
	if r := now.GetLast(); r.GetTick() != old.GetLast().GetTick() {
		x := about(CongressDecided, r.GetResolution())
		x.Reason = uint8(r.GetVerdict()) //nolint:gosec // At most 3.
		if x.Nation == c.own && r.GetVerdict() == pb.ResolutionVerdict_RESOLUTION_VERDICT_ADOPTED {
			x.Kind = CongressAgainst
		}
		c.note(x)
	}
	embargoed := func(x *pb.Congress) bool {
		return x.GetInForce().GetKind() == pb.ResolutionKind_RESOLUTION_KIND_EMBARGO && x.GetInForce().GetNation() == c.own
	}
	if embargoed(old) && !embargoed(now) {
		c.note(About{Kind: CongressEmbargoOver})
	}
}
