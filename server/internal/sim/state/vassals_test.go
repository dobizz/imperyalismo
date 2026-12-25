package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func vassalTerm(vassal pb.TreatySide, tribute uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: vassal, TributePercent: tribute}}}
}

func annexTerm(vassal pb.TreatySide) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Annexation{Annexation: &pb.TreatyAnnexation{Vassal: vassal}}}
}

func releaseCommand(nation string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ReleaseVassal{ReleaseVassal: &pb.ReleaseVassal{Nation: nation}}}
}

// refused sends a command and checks its result, and that it changed nothing.
func refused(t *testing.T, m *Match, seat kernel.Seat, command *pb.Command, want kernel.Result) {
	t.Helper()
	before := encoded(t, m.State())
	if got := send(t, m, seat, command); got != want {
		t.Errorf("seat %d: %v gives %d, want %d", seat, command, got, want)
	}
	if want == kernel.Accepted {
		return
	}
	if m.Tick()%kernel.Tick(kernel.Economy) != 0 && string(encoded(t, m.State())) != string(before) {
		t.Errorf("seat %d: %v changed something", seat, command)
	}
}

func overlord(t *testing.T, m *Match, seat kernel.Seat) world.NationID {
	t.Helper()
	return m.State().Treaties.Overlord(nationAt(t, m, seat))
}

func reload(t *testing.T, m *Match) *Match {
	t.Helper()
	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	return restored
}

// France pays England its share of the taxes of every hour, also when the match is saved within the hour.
func TestTribute(t *testing.T) {
	t.Parallel()
	free, bound := concert(t), concert(t)
	for m, tribute := range map[*Match]uint32{free: 0, bound: 30} { // Two matches that do not touch each other.
		sign(t, m, english, french, vassalTerm(other, tribute), pays(sender, 5_000, 0))
	}
	england, france := nationAt(t, free, english), nationAt(t, free, french)
	const minute = kernel.Tick(kernel.Economy)
	steps(t, bound, hour-minute-1)
	before := bound.State().Economy.Taxed(france)
	steps(t, bound, hour-1)
	last := bound.State().Economy.Taxed(france)
	bound = reload(t, bound)
	steps(t, bound, hour)
	steps(t, free, hour)
	want, err := (last + last - before).Scale(30, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := treasury(bound, english) - treasury(free, english); got != want || got <= 0 {
		t.Errorf("England got %d, want %d", got, want)
	}
	if got := treasury(free, french) - treasury(bound, french); got != want {
		t.Errorf("France paid %d, want %d", got, want)
	}
	if bound.State().Economy.Taxed(france) != 0 || bound.State().Economy.Taxed(england) != 0 {
		t.Error("the next hour does not start at zero")
	}
}

func TestVassalageCommands(t *testing.T) {
	t.Parallel()
	m := concert(t)
	refused(t, m, english, proposeTo("france", vassalTerm(0, 10)), kernel.Malformed)
	refused(t, m, english, proposeTo("france", vassalTerm(other, 31)), kernel.Malformed)
	refused(t, m, english, proposeTo("france", annexTerm(0)), kernel.Malformed)
	refused(t, m, english, proposeTo("france", vassalTerm(other, 1), annexTerm(other)), kernel.Malformed)
	refused(t, m, english, releaseCommand(""), kernel.Malformed)
	for _, key := range []string{"france", "england", "atlantis"} {
		refused(t, m, english, releaseCommand(key), kernel.InvalidTarget)
	}
	sign(t, m, english, french, vassalTerm(other, 10))
	refused(t, m, venetian, proposeTo("france", vassalTerm(other, 10)), kernel.NotAble)
	refused(t, m, french, proposeTo("venice", pactTerm(diplomacy.PactDefensive)), kernel.NotAble)
	refused(t, m, french, warCommand("venice"), kernel.NotAble)
	refused(t, m, french, releaseCommand("england"), kernel.InvalidTarget)
	refused(t, m, venetian, releaseCommand("france"), kernel.InvalidTarget)
	must(t, m, english, releaseCommand("france"))
	refused(t, m, english, releaseCommand("france"), kernel.InvalidTarget)
	if overlord(t, m, french) != 0 {
		t.Error("France is not free")
	}
	must(t, m, french, warCommand("venice"))
}

// A war can end with one side as the vassal of the other, and a vassal gives up its closer pacts.
func TestVassalageWithPeace(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, french, venetian, pactTerm(diplomacy.PactAlliance))
	must(t, m, english, warCommand("france"))
	refused(t, m, french, proposeTo("england", vassalTerm(sender, 10)), kernel.NotAble)
	wantCalls(t, m, venetian, "france against england!")
	venice := reputation(t, m, venetian)
	sign(t, m, french, english, vassalTerm(sender, 10), peaceTerm())
	if atWar(t, m, english, french) || overlord(t, m, french) != nationAt(t, m, english) {
		t.Error("no peace or no vassal")
	}
	wantCalls(t, m, venetian)
	if pact(t, m, french, venetian) != diplomacy.NoPact || reputation(t, m, venetian) != venice {
		t.Error("the alliance did not end honourably")
	}
	refused(t, m, english, warCommand("france"), kernel.NotAble) // The truce.
	reload(t, m)
}

// The overlord of a nation that is attacked is called, and the call binds even if it has a pact with the attacker.
func TestProtection(t *testing.T) {
	t.Parallel()
	prepare := func(t *testing.T) *Match {
		m := concert(t)
		sign(t, m, english, french, vassalTerm(other, 10))
		sign(t, m, english, danish, pactTerm(diplomacy.PactNonAggression))
		must(t, m, danish, warCommand("france"))
		wantCalls(t, m, english, "france against denmark!")
		return reload(t, m)
	}
	ended := func(t *testing.T, m *Match, before int64) {
		t.Helper()
		if got := reputation(t, m, english); got >= before || overlord(t, m, french) != 0 || atWar(t, m, english, danish) {
			t.Errorf("reputation from %d to %d, overlord %d", before, got, overlord(t, m, french))
		}
		if _, later := m.State().Treaties.NoticeUntil(m.Tick(), nationAt(t, m, english), nationAt(t, m, french)); !later {
			t.Error("England can strike at once")
		}
		reload(t, m)
	}
	t.Run("joined", func(t *testing.T) {
		m := prepare(t)
		must(t, m, english, answer("france", "denmark", true))
		steps(t, m, m.Tick()+noticeHours) // Because of the pact with Denmark.
		if !atWar(t, m, english, danish) || overlord(t, m, french) == 0 {
			t.Error("England does not protect France")
		}
		wantCalls(t, m, french) // The vassal is not called to the wars of its overlord.
	})
	t.Run("refused", func(t *testing.T) {
		m := prepare(t)
		before := reputation(t, m, english)
		must(t, m, english, answer("france", "denmark", false))
		ended(t, m, before)
	})
	t.Run("silent", func(t *testing.T) {
		m := prepare(t)
		before := reputation(t, m, english)
		until := kernel.Tick(obligations(t, m, english).GetCalls()[0].GetUntilTick())
		steps(t, m, until-1)
		if overlord(t, m, french) == 0 {
			t.Error("England lost its time")
		}
		steps(t, m, until)
		ended(t, m, before)
	})
	t.Run("released", func(t *testing.T) {
		m := prepare(t)
		before := reputation(t, m, english)
		must(t, m, english, releaseCommand("france"))
		wantCalls(t, m, english)
		if reputation(t, m, english) != before {
			t.Error("a release costs reputation")
		}
	})
}

// A vassal is not called when its overlord is attacked, and its old wars go on without the overlord.
func TestWarsAroundAVassal(t *testing.T) {
	t.Parallel()
	m := concert(t)
	must(t, m, danish, warCommand("france"))
	sign(t, m, english, french, vassalTerm(other, 10))
	wantCalls(t, m, english)
	if !atWar(t, m, danish, french) {
		t.Error("the old war ended")
	}
	must(t, m, austrian, warCommand("england"))
	wantCalls(t, m, french)
}

func TestBreakingAway(t *testing.T) {
	t.Parallel()
	m := concert(t)
	number := sign(t, m, english, french, vassalTerm(other, 10))
	before := reputation(t, m, french)
	must(t, m, french, breakWith("england", number))
	if overlord(t, m, french) != 0 || reputation(t, m, french) >= before {
		t.Error("France is a vassal, or paid nothing")
	}
	if !slices.Contains(warfare(t, m, english).GetCauses(), "france") {
		t.Error("England has no cause for war")
	}
	must(t, m, french, warCommand("england"))
	if atWar(t, m, english, french) {
		t.Error("the war starts without notice")
	}
	// The overlord may do the same with a notice, which breaks the treaty.
	m = concert(t)
	sign(t, m, english, french, vassalTerm(other, 10))
	must(t, m, french, warCommand("england"))
	if overlord(t, m, french) != 0 || atWar(t, m, english, french) {
		t.Error("a notice of war does not free France, or needs no time")
	}
}

// An overlord that goes bankrupt or loses its last province has no vassals.
func TestVassalOfAFallenOverlord(t *testing.T) {
	t.Parallel()
	for name, fall := range map[string]func(*testing.T, *Match){
		"bankrupt": func(t *testing.T, m *Match) { makeBankrupt(t, m, english) },
		"landless": func(t *testing.T, m *Match) {
			s := m.State()
			for p := range s.World.Provinces() {
				if p.Owner == nationAt(t, m, english) {
					if err := s.Cede(p.ID, 0, m.Tick()); err != nil {
						t.Fatal(err)
					}
				}
			}
		},
	} {
		m := concert(t)
		sign(t, m, english, french, vassalTerm(other, 10))
		sign(t, m, english, venetian, vassalTerm(other, 10))
		fall(t, m)
		steps(t, m, m.Tick()+2*kernel.Tick(kernel.Economy))
		if overlord(t, m, french) != 0 || overlord(t, m, venetian) != 0 {
			t.Errorf("%s: there are still vassals", name)
		}
	}
}

// A match of version 12 had no vassals, and does not know the taxes of the hour.
func TestReadsVersion12(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	forgetTaxes(t, m)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn13(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(12, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(s.Treaties.Vassals()) != 0 {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}
