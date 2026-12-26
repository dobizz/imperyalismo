package planner

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// What counts besides the relation when the nation takes sides in a Congress.
	friendVote, enemyVote, leaderVote = 100, 200, 50
	// hatred is the relation from which on it proposes something against a nation with which it is at peace.
	hatred = -50
)

// attend votes in a Congress, or proposes something to the next one.
func (t *talks) attend() {
	c := t.view.GetCongress()
	switch {
	case c.GetMotion() != nil:
		t.vote(c)
	case c.GetSession() > 0 && t.view.GetTick() < c.GetVoteTick():
		t.resolve(c)
	}
}

// esteem is how much the nation wants another to win a vote.
func (t *talks) esteem(p *power) int64 {
	points := p.relation
	if t.friend(p) {
		points += friendVote
	}
	if p.atWar || p.noticed {
		points -= enemyVote
	}
	if p == t.leader {
		points -= leaderVote
	}
	return points
}

// vote takes the side of the nation that it likes better. It says nothing if its silence means the same.
func (t *talks) vote(c *pb.Congress) {
	proposer, target := t.by[c.GetMotion().GetProposer()], t.by[c.GetMotion().GetNation()]
	if !c.GetMayVote() || proposer == nil || target == nil || !t.ready("congress", shortThought) {
		return
	}
	now := c.GetSilentFavour()
	if c.Favour != nil { //nolint:protogetter // Whether it is there matters.
		now = c.GetFavour()
	}
	if favour := t.esteem(proposer) > t.esteem(target); favour != now {
		t.say(&pb.Command{Intention: &pb.Command_CastVote{CastVote: &pb.CastVote{Session: c.GetSession(), Favour: favour}}})
	}
}

// resolve proposes something against the nation that it likes least, if that is bad enough: the claim that it has to land
// of it, or else an embargo on an enemy and a condemnation of anybody else. One proposal is enough for a Congress. It takes
// it back when the two are friends again.
func (t *talks) resolve(c *pb.Congress) {
	for _, r := range c.GetProposals() {
		if r.GetProposer() != t.self.nation {
			continue
		}
		if p := t.by[r.GetNation()]; p != nil && t.friend(p) {
			t.say(&pb.Command{Intention: &pb.Command_WithdrawResolution{WithdrawResolution: &pb.WithdrawResolution{}}})
		}
		return
	}
	var worst *power
	seats := map[string]bool{}
	for _, d := range c.GetDelegates() {
		seats[d.GetNation()] = true
	}
	for _, p := range t.list {
		if seats[p.nation] && !t.friend(p) && t.esteem(p) <= hatred && (worst == nil || t.esteem(p) < t.esteem(worst)) {
			worst = p
		}
	}
	if worst == nil || !t.ready("resolution", shortThought) {
		return
	}
	r := &pb.ProposeResolution{Kind: pb.ResolutionKind_RESOLUTION_KIND_CONDEMNATION, Nation: worst.nation}
	if worst.atWar {
		r.Kind = pb.ResolutionKind_RESOLUTION_KIND_EMBARGO
	}
	for _, x := range c.GetClaims() {
		if x.GetNation() == worst.nation {
			r = &pb.ProposeResolution{Kind: pb.ResolutionKind_RESOLUTION_KIND_CLAIM, Province: x.GetProvince()}
			break
		}
	}
	t.say(&pb.Command{Intention: &pb.Command_ProposeResolution{ProposeResolution: r}})
}

// recognised reports whether a Congress has recognised the claim of the nation to a province.
func (t *talks) recognised(province string) bool {
	r := t.view.GetCongress().GetInForce()
	return r.GetKind() == pb.ResolutionKind_RESOLUTION_KIND_CLAIM && r.GetProposer() == t.self.nation && r.GetProvince() == province
}
