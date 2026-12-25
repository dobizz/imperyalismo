package vision

import (
	"cmp"
	"iter"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Espionage says what each nation may know of its spies, and what they show it.
type Espionage interface {
	Report(nation world.NationID) espionage.Report
	// Watches gives the provinces that spies show, as [Params.Watched] needs them.
	Watches() iter.Seq[world.Watch]
	// Revision changes whenever a report does.
	Revision() uint64
}

// updateEspionage looks at the spies again if anything about them has changed.
func (v *Vision) updateEspionage() {
	if v.books.Espionage != nil && v.books.Espionage.Revision() != v.espionageRevision {
		v.readEspionage()
	}
}

// readEspionage makes the espionage part of every view, once for all connections of a nation. What did not change
// stays the same object.
func (v *Vision) readEspionage() {
	if v.books.Espionage == nil {
		return
	}
	v.espionageRevision = v.books.Espionage.Revision()
	for id, s := range v.nations {
		if s != nil && !s.minor {
			now := v.viewEspionage(v.books.Espionage.Report(world.NationID(id))) //nolint:gosec // An index.
			if s.espionage == nil || espionageDelta(s.espionage, now) != nil {
				s.espionage = now
			}
		}
	}
}

// The numbers of these in package espionage are its own business.
var (
	viewMissions = [...]pb.SpyMission{
		espionage.Idle:     pb.SpyMission_SPY_MISSION_UNSPECIFIED,
		espionage.Scout:    pb.SpyMission_SPY_MISSION_SCOUT,
		espionage.Steal:    pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY,
		espionage.Sabotage: pb.SpyMission_SPY_MISSION_SABOTAGE,
		espionage.Counter:  pb.SpyMission_SPY_MISSION_COUNTER_SPY,
	}
	viewOutcomes = [...]pb.SpyOutcome{
		espionage.Failure: pb.SpyOutcome_SPY_OUTCOME_FAILURE,
		espionage.Success: pb.SpyOutcome_SPY_OUTCOME_SUCCESS,
		espionage.Nothing: pb.SpyOutcome_SPY_OUTCOME_FOUND_NOTHING,
		espionage.Caught:  pb.SpyOutcome_SPY_OUTCOME_CAUGHT,
	}
)

// viewEspionage turns the report about the spies of a nation into what that nation sees. It is an allow-list too.
//
//nolint:gosec // Ticks have 32 bits for 27 years, and the other numbers are small and never negative.
func (v *Vision) viewEspionage(r espionage.Report) *pb.Espionage {
	e := &pb.Espionage{RecruitPrice: int64(r.RecruitPrice), MostSpies: uint32(r.MostSpies)}
	for _, m := range r.Missions {
		e.Missions = append(e.Missions, &pb.SpyMissionTerms{
			Mission: viewMissions[m.Mission], Price: int64(m.Price), Minutes: uint32(m.Minutes),
		})
	}
	for _, s := range r.Spies {
		spy := &pb.Spy{
			Id: s.Number, Skill: uint32(s.Skill), Mission: viewMissions[s.Duty], Nation: v.nationKey(s.Target),
			Province: v.provinceKey(s.Province), Technology: s.Technology, EndTick: uint32(s.Until),
		}
		for _, c := range s.Chances {
			spy.Chances = append(spy.Chances, &pb.SpyChance{
				Mission: viewMissions[c.Mission], SuccessPercent: uint32(c.Success), LeastCapturePercent: uint32(c.Capture),
			})
		}
		e.Spies = append(e.Spies, spy)
	}
	for _, x := range r.Entries {
		e.Reports = append(e.Reports, &pb.SpyReport{
			Number: x.Number, Tick: uint32(x.Tick), Outcome: viewOutcomes[x.Outcome], Mission: viewMissions[x.Mission],
			Nation: v.nationKey(x.Nation), Spy: x.Spy, Province: v.provinceKey(x.Province),
			Technology: string(x.Technology), Captured: x.Captured, UntilTick: uint32(x.Until),
		})
	}
	return e
}

// provinceKey returns the content key of a province, or nothing for 0.
func (v *Vision) provinceKey(id world.ProvinceID) string {
	p, _ := v.world.Province(id)
	return p.Key
}

func compareSpies(a, b *pb.Spy) int { return cmp.Compare(a.GetId(), b.GetId()) }

func equalSpies(a, b *pb.Spy) bool { return proto.Equal(a, b) } // There are few.

func compareReports(a, b *pb.SpyReport) int { return cmp.Compare(a.GetNumber(), b.GetNumber()) }

// equalReports is true for the same number, because a report never changes.
func equalReports(a, b *pb.SpyReport) bool { return compareReports(a, b) == 0 }

// espionageDelta returns what turns one espionage of a nation into another, or nil if they are the same. The
// prices never change.
func espionageDelta(before, now *pb.Espionage) *pb.EspionageDelta {
	if before == now {
		return nil
	}
	d := &pb.EspionageDelta{}
	var spies []*pb.Spy
	d.Spies, spies = changes(before.GetSpies(), now.GetSpies(), compareSpies, equalSpies)
	for _, s := range spies {
		d.RemovedSpies = append(d.RemovedSpies, s.GetId())
	}
	var reports []*pb.SpyReport
	d.Reports, reports = changes(before.GetReports(), now.GetReports(), compareReports, equalReports)
	for _, r := range reports {
		d.RemovedReports = append(d.RemovedReports, r.GetNumber())
	}
	if len(d.Spies)+len(d.RemovedSpies)+len(d.Reports)+len(d.RemovedReports) == 0 { // It changed and changed back.
		return nil
	}
	return d
}

// onlyGoneSpies returns the part of a delta that is not in a snapshot: what is gone.
func onlyGoneSpies(d *pb.EspionageDelta) *pb.EspionageDelta {
	if d == nil {
		return nil
	}
	return &pb.EspionageDelta{RemovedSpies: d.RemovedSpies, RemovedReports: d.RemovedReports}
}
