package planner

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// congressOf puts a Congress into a view, in which nations can propose resolutions.
func congressOf(v *pb.ViewSnapshot) *pb.Congress {
	v.Congress = &pb.Congress{Session: 2, VoteTick: v.Tick + 60*ticksPerMinute, DecideTick: v.Tick + 90*ticksPerMinute}
	for _, r := range v.Relations {
		v.Congress.Delegates = append(v.Congress.Delegates, &pb.Delegate{Nation: r.Nation, Votes: r.Reputation})
	}
	return v.Congress
}

func TestCongress(t *testing.T) {
	kind := pb.ResolutionKind_RESOLUTION_KIND_EMBARGO
	voteOn := func(v *pb.ViewSnapshot, proposer, nation string) *pb.Congress {
		c := congressOf(v)
		c.Motion, c.MayVote = &pb.Resolution{Kind: kind, Proposer: proposer, Nation: nation}, true
		return c
	}
	hated := func(v *pb.ViewSnapshot) { relate(v, "songhai", -80, 70) }
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		// Votes.
		"it likes the target better": {func(v *pb.ViewSnapshot) {
			relate(v, "songhai", 9, 70)
			voteOn(v, "france", "songhai").SilentFavour = true
		}, []string{"vote 2: false"}},
		"its silence says the same": {func(v *pb.ViewSnapshot) {
			relate(v, "songhai", 9, 70)
			voteOn(v, "france", "songhai")
		}, nil},
		"it is at war with the target": {func(v *pb.ViewSnapshot) {
			atWar(v, "songhai")
			relate(v, "songhai", 50, 70)
			voteOn(v, "france", "songhai")
		}, []string{"vote 2: true"}},
		"the target is a friend": {func(v *pb.ViewSnapshot) {
			bound(v, "songhai", pb.PactKind_PACT_KIND_NON_AGGRESSION)
			relate(v, "france", 50, 70)
			voteOn(v, "france", "songhai").SilentFavour = true
		}, []string{"vote 2: false"}},
		"it has voted already": {func(v *pb.ViewSnapshot) {
			hated(v)
			voteOn(v, "france", "songhai").Favour = proto.Bool(true)
		}, nil},
		"it changes its mind": {func(v *pb.ViewSnapshot) {
			hated(v)
			voteOn(v, "france", "songhai").Favour = proto.Bool(false)
		}, []string{"vote 2: true"}},
		"the vote is about itself": {func(v *pb.ViewSnapshot) { voteOn(v, "france", "kongo").MayVote = false }, nil},
		"a side that it does not know": {func(v *pb.ViewSnapshot) {
			voteOn(v, "atlantis", "songhai").SilentFavour = true
		}, nil},

		// Resolutions.
		"it hates nobody": {func(v *pb.ViewSnapshot) { congressOf(v) }, nil},
		"it hates somebody": {func(v *pb.ViewSnapshot) {
			hated(v)
			relate(v, "france", -60, 70)
			congressOf(v)
		}, []string{"resolve 3 on songhai"}},
		"it is at war": {func(v *pb.ViewSnapshot) {
			atWar(v, "songhai")
			v.Warfare.Wars[0].SinceTick = v.Tick
			congressOf(v)
		}, []string{"resolve 1 on songhai"}},
		"it has a claim": {func(v *pb.ViewSnapshot) {
			hated(v)
			congressOf(v).Claims = []*pb.CongressClaim{{Province: "p7", Nation: "france"}, {Province: "p8", Nation: "songhai"}}
		}, []string{"resolve 2 on p8"}},
		"it has proposed something": {func(v *pb.ViewSnapshot) {
			hated(v)
			congressOf(v).Proposals = []*pb.Resolution{{Kind: kind, Proposer: "france", Nation: "kongo"}, {Kind: kind, Proposer: "kongo", Nation: "songhai"}}
		}, nil},
		"they are friends again": {func(v *pb.ViewSnapshot) {
			bound(v, "songhai", pb.PactKind_PACT_KIND_ALLIANCE)
			congressOf(v).Proposals = []*pb.Resolution{{Kind: kind, Proposer: "kongo", Nation: "songhai"}}
		}, []string{"withdraw the resolution"}},
		"whom it hates has no seat any more": {func(v *pb.ViewSnapshot) {
			hated(v)
			x := congressOf(v)
			x.Delegates = slices.DeleteFunc(x.Delegates, func(d *pb.Delegate) bool { return d.Nation == "songhai" })
		}, nil},
		"no other Congress": {func(v *pb.ViewSnapshot) {
			hated(v)
			congressOf(v).Session = 0
		}, nil},
		"too late to propose": {func(v *pb.ViewSnapshot) {
			hated(v)
			congressOf(v).VoteTick = v.Tick
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			v := courtOf("kongo", "kongo", "kongo")
			c.change(v)
			if got := begins(t, v, shortThought); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// A province to which the claim is recognised costs a quarter, so that it can demand more.
func TestDemandsWithARecognisedClaim(t *testing.T) {
	for proposer, want := range map[string]string{
		"kongo":  "demand of japan: [p3 p4] and 0",
		"france": "demand of japan: [p3] and 0",
	} {
		v := courtOf("kongo", "kongo", "kongo", "japan/kongo", "japan")
		embassyWith(v, "japan", 1, 1, 0, 0)
		atWar(v, "japan")
		points(v, "japan", 20, 5)
		add(v, "kongo", "pikemen", 30, 0, 0)
		v.Economy.Governance.Capacity = 200
		conference(v, "japan", &pb.ConferenceParty{Nation: "kongo"})
		v.Congress = &pb.Congress{InForce: &pb.Resolution{
			Kind: pb.ResolutionKind_RESOLUTION_KIND_CLAIM, Proposer: proposer, Nation: "japan", Province: "p4",
		}}
		if got := begins(t, v, 0); !slices.Equal(got, []string{want}) {
			t.Errorf("the claim of %s: %q, want %q", proposer, got, want)
		}
	}
}
