package state

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	scouts     = pb.SpyMission_SPY_MISSION_SCOUT
	steals     = pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY
	sabotages  = pb.SpyMission_SPY_MISSION_SABOTAGE
	counterSpy = pb.SpyMission_SPY_MISSION_COUNTER_SPY
)

func recruitSpyCommand() *pb.Command {
	return &pb.Command{Intention: &pb.Command_RecruitSpy{RecruitSpy: &pb.RecruitSpy{}}}
}

func sendSpyCommand(m *pb.SendSpy) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SendSpy{SendSpy: m}}
}

func spyInCommand(spy uint32, mission pb.SpyMission, province string) *pb.Command {
	return sendSpyCommand(&pb.SendSpy{Spy: spy, Mission: mission, Province: province})
}

func stealCommand(spy uint32, nation, technology string) *pb.Command {
	return sendSpyCommand(&pb.SendSpy{Spy: spy, Mission: steals, Nation: nation, Technology: technology})
}

func guardHomeCommand(spy uint32) *pb.Command {
	return sendSpyCommand(&pb.SendSpy{Spy: spy, Mission: counterSpy})
}

func recallSpyCommand(spy uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_RecallSpy{RecallSpy: &pb.RecallSpy{Spy: spy}}}
}

func dismissSpyCommand(spy uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_DismissSpy{DismissSpy: &pb.DismissSpy{Spy: spy}}}
}

// spyNumbers returns an edit of the balance numbers of the spies.
func spyNumbers(numbers map[string]string) func(fstest.MapFS) {
	return func(files fstest.MapFS) {
		file := files["balance/espionage.yaml"]
		for key, value := range numbers {
			file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}"+value))
		}
	}
}

// newSpyDuel is newDuel with missions of a minute that end in one way.
func newSpyDuel(t *testing.T, success, capture string) (*Match, *content.Set) {
	t.Helper()
	numbers := map[string]string{
		"spy_success_maximum_percent": "100", "spy_capture_maximum_percent": "100", "spy_scout_sight_minutes": "2",
		"spy_skill_success_percent": "0",
	}
	for _, mission := range []string{"scout", "steal", "sabotage"} {
		numbers["spy_"+mission+"_minutes"] = "1"
		numbers["spy_"+mission+"_success_percent"] = success
		numbers["spy_"+mission+"_capture_percent"] = capture
	}
	config := fullMatch()
	config.Content = eventContent(t, "embargo", spyNumbers(numbers))
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", 3: "venice"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	for seat := range kernel.Seat(3) {
		nation, _ := m.State().Nation(seat + 1)
		give(t, m, nation, economy.Money, 1_000_000)
	}
	return m, config.Content
}

// provinceOf returns a province of another seat as the first one knows it: one that it has explored, and
// one that it has not.
func provinceOf(t *testing.T, m *Match, owner kernel.Seat, explored bool) world.Province {
	t.Helper()
	viewer, _ := m.State().Nation(1)
	nation, _ := m.State().Nation(owner)
	for p := range m.State().World.Provinces() {
		if _, known := m.vision.Vision().KnownOwner(viewer, p.ID); p.Owner == nation && known == explored {
			return p
		}
	}
	t.Fatalf("no province of seat %d with explored %t", owner, explored)
	return world.Province{}
}

func TestSpyCommands(t *testing.T) {
	t.Parallel()
	m, _ := newSpyDuel(t, "0", "0")
	expect := func(name string, commands []*pb.Command, want ...kernel.Result) {
		t.Helper()
		if got := sendAll(t, m, 1, commands...); !slices.Equal(got, want) {
			t.Errorf("%s: results = %v, want %v", name, got, want)
		}
	}
	const (
		done, unable    = kernel.Accepted, kernel.NotAble
		refused, broken = kernel.InvalidTarget, kernel.Malformed
	)
	near, hidden := provinceOf(t, m, 2, true), provinceOf(t, m, 3, false)
	own := provinceOf(t, m, 1, true)
	var sea, nobodys string
	england, _ := m.State().Nation(1)
	for p := range m.State().World.Provinces() {
		if owner, known := m.vision.Vision().KnownOwner(england, p.ID); known && p.Sea {
			sea = p.Key
		} else if known && owner == 0 {
			nobodys = p.Key
		}
	}
	if sea == "" || nobodys == "" {
		t.Fatal("England has not explored a sea and a free province")
	}
	open := openTechs(t, m, 1)[0]
	expect("nobody to send", []*pb.Command{
		guardHomeCommand(1), recallSpyCommand(1), dismissSpyCommand(1),
	}, refused, refused, refused)
	expect("recruits", []*pb.Command{
		recruitSpyCommand(), recruitSpyCommand(), recruitSpyCommand(), recruitSpyCommand(), recruitSpyCommand(),
	}, done, done, done, done, unable)
	// A province that is hidden and one that does not exist get the same answer, and so do nations.
	expect("targets", []*pb.Command{
		spyInCommand(1, scouts, hidden.Key), spyInCommand(1, scouts, "atlantis"), spyInCommand(1, scouts, own.Key),
		spyInCommand(1, scouts, sea), spyInCommand(1, sabotages, nobodys), spyInCommand(1, sabotages, hidden.Key),
		stealCommand(1, "japan", open), stealCommand(1, "atlantis", open), stealCommand(1, "england", open),
		stealCommand(1, "france", lateTech), stealCommand(1, "france", "alchemy"),
	}, refused, refused, refused, refused, refused, refused, refused, refused, refused, unable, broken)
	expect("missions", []*pb.Command{
		spyInCommand(1, scouts, near.Key), spyInCommand(2, sabotages, near.Key), stealCommand(3, "venice", open),
		guardHomeCommand(4), guardHomeCommand(4), guardHomeCommand(1), recallSpyCommand(3), recallSpyCommand(3), dismissSpyCommand(2),
		recallSpyCommand(2),
	}, done, done, done, done, unable, unable, done, unable, done, refused)
	// The spies of another player are as good as missing.
	if got := sendAll(t, m, 2, recallSpyCommand(1), dismissSpyCommand(1)); !slices.Equal(got, []kernel.Result{refused, refused}) {
		t.Errorf("the spies of another player: %v", got)
	}

	view, _ := m.View(1)
	spies := view.GetEspionage().GetSpies()
	if len(spies) != 3 || spies[0].GetMission() != scouts || spies[0].GetProvince() != near.Key || spies[0].GetNation() != "france" ||
		spies[0].GetEndTick() != 300 || spies[1].GetMission() != 0 || spies[2].GetMission() != counterSpy || spies[2].GetEndTick() != 0 {
		t.Errorf("spies = %v", spies)
	}
	other, _ := m.View(2)
	if e := other.GetEspionage(); e == nil || len(e.GetSpies()) != 0 || len(e.GetReports()) != 0 {
		t.Errorf("France sees %v", e)
	}
	steps(t, m, 300)
	view, _ = m.View(1)
	if r := view.GetEspionage().GetReports(); len(r) != 1 || r[0].GetOutcome() != pb.SpyOutcome_SPY_OUTCOME_FAILURE || r[0].GetTick() != 300 {
		t.Errorf("reports = %v", r)
	}
	if err := m.State().Ledger.Check(); err != nil {
		t.Error(err)
	}
}

func TestDecodeSendSpy(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]*pb.Command{
		"no spy":                    guardHomeCommand(0),
		"no mission":                sendSpyCommand(&pb.SendSpy{Spy: 1}),
		"unknown mission":           sendSpyCommand(&pb.SendSpy{Spy: 1, Mission: 99}),
		"scout nowhere":             spyInCommand(1, scouts, ""),
		"sabotage and a nation":     sendSpyCommand(&pb.SendSpy{Spy: 1, Mission: sabotages, Province: "x", Nation: "france"}),
		"theft of nothing":          stealCommand(1, "france", ""),
		"theft from nobody":         stealCommand(1, "", "gunpowder"),
		"theft in a province":       sendSpyCommand(&pb.SendSpy{Spy: 1, Mission: steals, Nation: "france", Technology: "x", Province: "x"}),
		"counter-spy in a province": spyInCommand(1, counterSpy, "x"),
		"recall nobody":             recallSpyCommand(0),
		"dismiss nobody":            dismissSpyCommand(0),
	} {
		if o, err := decode(mustMarshal(t, c)); err == nil {
			t.Errorf("%s: decoded as %v", name, o)
		}
	}
}

// A mission works from the command to the view, also across a restart.
func TestMissionsOfAMatch(t *testing.T) {
	t.Parallel()
	m, set := newSpyDuel(t, "100", "0")
	england, _ := m.State().Nation(1)
	venice, _ := m.State().Nation(3)
	stolen := openTechs(t, m, 1)[0]
	if !m.State().Tech.Knows(venice, content.TechRef(stolen)) {
		if err := m.State().Tech.Learn(0, venice, content.TechRef(stolen)); err != nil {
			t.Fatal(err)
		}
	}
	// A province of France of which England sees only a part.
	near := provinceOf(t, m, 2, true)
	hidden := func(m *Match) (count int) {
		for _, l := range landOf(t, m.State().World) {
			if l.province == near.ID && m.vision.Vision().Level(england, l.hex) != vision.Visible {
				count++
			}
		}
		return count
	}
	if hidden(m) == 0 {
		t.Fatal("England sees the whole province already")
	}
	for range 3 {
		if got := send(t, m, 1, recruitSpyCommand()); got != kernel.Accepted {
			t.Fatal(got)
		}
	}
	working := m.State().Economy.Working(near.ID)
	for _, c := range []*pb.Command{
		spyInCommand(1, scouts, near.Key), spyInCommand(2, sabotages, near.Key), stealCommand(3, "venice", stolen),
	} {
		if got := send(t, m, 1, c); got != kernel.Accepted {
			t.Fatal(got)
		}
	}
	restored, err := Restore(snapshot(t, m), set)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []*Match{m, restored} {
		steps(t, m, 300)
		if hidden(m) != 0 {
			t.Error("the scouted province is not visible")
		}
		if m.State().Economy.Working(near.ID) != working-1 {
			t.Error("the sabotage stopped nothing")
		}
		view, _ := m.View(1)
		reports := view.GetEspionage().GetReports()
		if len(reports) != 3 || slices.ContainsFunc(reports, func(r *pb.SpyReport) bool {
			return r.GetOutcome() != pb.SpyOutcome_SPY_OUTCOME_SUCCESS || r.GetCaptured()
		}) {
			t.Errorf("reports = %v", reports)
		}
		progress := uint32(0)
		for _, u := range view.GetTechnology().GetUnknown() {
			if u.GetTechnology() == stolen {
				progress = u.GetDone()
			}
		}
		if progress == 0 {
			t.Error("nothing was stolen")
		}
		victim, _ := m.View(2)
		stopped := 0
		for _, p := range victim.GetEconomy().GetProvinces() {
			for _, b := range p.GetBuildings() {
				if b.GetLimit() == pb.BuildingLimit_BUILDING_LIMIT_SABOTAGE {
					stopped++
				}
			}
		}
		if stopped != 1 || len(victim.GetEspionage().GetReports()) != 0 {
			t.Errorf("the victim sees %d buildings stopped and reports %v", stopped, victim.GetEspionage().GetReports())
		}
	}
	again, err := Restore(snapshot(t, m), set) // While the province is in sight.
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []*Match{m, restored, again} {
		steps(t, m, 899)
		if hidden(m) != 0 {
			t.Error("the province goes out of sight early")
		}
		steps(t, m, 901)
		if hidden(m) == 0 {
			t.Error("the province stays in sight")
		}
	}
	if hash(t, m) != hash(t, restored) || hash(t, m) != hash(t, again) {
		t.Error("the restored matches differ")
	}
	a, _ := m.View(1)
	b, _ := again.View(1)
	if !proto.Equal(a, b) {
		t.Error("the views differ")
	}
}

func TestCaughtSpy(t *testing.T) {
	t.Parallel()
	m, _ := newSpyDuel(t, "0", "100")
	send(t, m, 1, recruitSpyCommand())
	near := provinceOf(t, m, 2, true)
	if got := send(t, m, 1, spyInCommand(1, sabotages, near.Key)); got != kernel.Accepted {
		t.Fatal(got)
	}
	steps(t, m, 300)
	thief, _ := m.View(1)
	if r := thief.GetEspionage().GetReports(); len(r) != 1 || !r[0].GetCaptured() || len(thief.GetEspionage().GetSpies()) != 0 {
		t.Errorf("the thief sees %v", thief.GetEspionage())
	}
	victim, _ := m.View(2)
	want := &pb.SpyReport{Number: 1, Tick: 300, Outcome: pb.SpyOutcome_SPY_OUTCOME_CAUGHT, Mission: sabotages, Nation: "england"}
	if r := victim.GetEspionage().GetReports(); len(r) != 1 || !proto.Equal(r[0], want) {
		t.Errorf("the victim sees %v, want %v", r, want)
	}
}

// Version 4 ended before the spies.
func TestReadsVersion4(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	if got := sendAll(t, m, 1, postCommand(sells, "wool", 6, 500), queueResearchCommand(openTechs(t, m, 1)[0])); got[0] != kernel.Accepted || got[1] != kernel.Accepted {
		t.Fatal(got)
	}
	steps(t, m, 310)
	restored, err := Restore(oldSnapshot(t, m, 4), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	restored.State().Military.SetChanceFrom(kernel.Hash{1}) // Nobody can know this any more.
	m.State().Military.SetChanceFrom(kernel.Hash{1})
	forgetTaxes(t, m) // Nor this.
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match differs from one that had spies all along")
	}
	for seat := range kernel.Seat(3) {
		view, _ := restored.View(seat + 1)
		if e := view.GetEspionage(); e == nil || len(e.GetSpies())+len(e.GetReports()) != 0 {
			t.Errorf("seat %d has %v", seat+1, e)
		}
	}
	for _, m := range []*Match{m, restored} {
		if got := send(t, m, 1, recruitSpyCommand()); got != kernel.Accepted {
			t.Error(got)
		}
		steps(t, m, 610)
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the matches part")
	}
}

func TestBrokenSpiesStopTheMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	if err := runTreaties(m.State(), 300, new(kernel.Stream)); !errors.Is(err, kernel.ErrStreamState) || !strings.Contains(err.Error(), "espionage") {
		t.Errorf("runTreaties() = %v", err)
	}
}
