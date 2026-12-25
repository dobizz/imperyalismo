package state

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
)

func queueResearchCommand(technology string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_QueueResearch{QueueResearch: &pb.QueueResearch{Technology: technology}}}
}

func moveResearchCommand(technology string, position uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_MoveResearch{MoveResearch: &pb.MoveResearch{Technology: technology, Position: position}}}
}

func cancelResearchCommand(technology string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelResearch{CancelResearch: &pb.CancelResearch{Technology: technology}}}
}

func teaches(giver pb.TreatySide, technology string) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Technology{Technology: &pb.TreatyTechnology{Giver: giver, Technology: technology}}}
}

// lateTech is a technology whose year does not come in a test.
const lateTech = "atmospheric_engine"

// openTechs returns technologies that the nation in a seat could research at once.
func openTechs(t *testing.T, m *Match, seat kernel.Seat) []string {
	t.Helper()
	nation, _ := m.State().Nation(seat)
	var list []string
	for key := range playersOnly().Techs.All() {
		if m.State().Tech.CanLearn(nation, content.TechRef(key)) && m.State().Tech.Available(m.Tick(), content.TechRef(key)) {
			list = append(list, key)
		}
	}
	if len(list) < 2 {
		t.Fatalf("only %v can be researched", list)
	}
	return list
}

func TestResearchCommands(t *testing.T) {
	t.Parallel()
	m := duel(t)
	open := openTechs(t, m, 1)
	nation, _ := m.State().Nation(1)
	view, _ := m.View(1)
	known := view.GetTechnology().GetKnown()[0]
	got := sendAll(t, m, 1,
		queueResearchCommand(lateTech), queueResearchCommand(open[0]), queueResearchCommand(open[1]), queueResearchCommand(open[0]),
		queueResearchCommand(known), queueResearchCommand("alchemy"),
		moveResearchCommand(open[1], 0), cancelResearchCommand(open[0]),
		moveResearchCommand(open[0], 0), cancelResearchCommand("alchemy"),
	)
	want := []kernel.Result{
		kernel.Accepted, kernel.Accepted, kernel.Accepted, kernel.NotAble,
		kernel.NotAble, kernel.Malformed,
		kernel.Accepted, kernel.Accepted,
		kernel.InvalidTarget, kernel.InvalidTarget,
	}
	if !slices.Equal(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
	// What another nation has in its queue is as good as missing.
	if got := sendAll(t, m, 2, cancelResearchCommand(open[1]), moveResearchCommand("alchemy", 0)); !slices.Equal(got, []kernel.Result{kernel.InvalidTarget, kernel.InvalidTarget}) {
		t.Errorf("the queue of another nation: %v", got)
	}
	for _, c := range []*pb.Command{queueResearchCommand(""), moveResearchCommand("", 1), cancelResearchCommand("")} {
		if o, err := decode(mustMarshal(t, c)); err == nil {
			t.Errorf("decode(%v) = %v, want an error", c, o)
		}
	}

	// The work is paid in the tech slot of the economy tick.
	give(t, m, nation, "paper", 100_000)
	steps(t, m, 300)
	view, _ = m.View(1)
	queue := view.GetTechnology().GetQueue()
	if len(queue) != 2 || queue[0].GetTechnology() != open[1] || queue[0].GetDone() != 1 ||
		queue[1].GetWait() != pb.WaitReason_WAIT_REASON_YEAR {
		t.Errorf("queue = %v", queue)
	}
	if m.State().Ledger.Flow(economy.Research, economy.Money) == 0 || m.State().Ledger.Flow(economy.Research, "paper") == 0 {
		t.Error("research took nothing")
	}
	other, _ := m.View(2)
	if len(other.GetTechnology().GetQueue()) != 0 {
		t.Error("another nation sees the queue")
	}
}

// The effects of the starting technologies work from the first tick, and those of a new one at once.
func TestTechnologyCounts(t *testing.T) {
	t.Parallel()
	m := duel(t)
	s := m.State()
	nation, _ := s.Nation(1)
	capital, _ := s.World.Nation(nation)
	home, _ := s.World.Province(capital.Capital)
	locked := func() bool {
		view, _ := m.View(1)
		for _, p := range view.GetEconomy().GetProvinces() {
			for _, b := range p.GetCanBuild() {
				if p.GetProvince() == home.Key && b.GetBuilding() == "powder_mill" {
					return false
				}
			}
		}
		return true
	}
	commands := []*pb.Command{queueCommand(home.Key, "powder_mill", ""), recruitCommand(home.Key, "bombards")}
	if s.Tech.Knows(nation, "gunpowder") {
		t.Fatal("the test needs a nation without gunpowder")
	}
	if got := sendAll(t, m, 1, commands...); !slices.Equal(got, []kernel.Result{kernel.NotAble, kernel.NotAble}) || !locked() {
		t.Errorf("without gunpowder: %v, locked %t", got, locked())
	}
	if err := s.Tech.Learn(m.Tick(), nation, "gunpowder"); err != nil {
		t.Fatal(err)
	}
	if got := sendAll(t, m, 1, commands...); !slices.Equal(got, []kernel.Result{kernel.Accepted, kernel.Accepted}) || locked() {
		t.Errorf("with gunpowder: %v, locked %t", got, locked())
	}
	for id, key := range map[int]string{1: "england", 2: "france"} {
		n, _ := s.Nation(kernel.Seat(id)) //nolint:gosec // Small.
		if fx := s.Tech.Effects(n); s.Economy.TariffIncomePercent(n) != fx.Number("tariff_income_percent", 100) {
			t.Errorf("%s: the economy does not know its technology", key)
		}
	}
	// A restored match has them too.
	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := m.View(1)
	b, _ := restored.View(1)
	if hash(t, m) != hash(t, restored) || !bytes.Equal(mustMarshal(t, a), mustMarshal(t, b)) {
		t.Error("the restored match differs")
	}
}

func TestTechnologyTreaties(t *testing.T) {
	t.Parallel()
	m := duel(t)
	s := m.State()
	one, _ := s.Nation(1)
	two, _ := s.Nation(2)
	taught := content.TechRef(openTechs(t, m, 2)[0])
	if err := s.Tech.Learn(m.Tick(), one, taught); err != nil && !errors.Is(err, tech.ErrPrerequisite) {
		t.Fatal(err)
	}
	if !s.Tech.Knows(one, taught) {
		t.Fatalf("the giver cannot learn %s", taught)
	}
	refuse := func(name string, seat kernel.Seat, want kernel.Result, command *pb.Command) {
		t.Helper()
		if got := send(t, m, seat, command); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
	refuse("before its year", 1, kernel.NotAble, proposeTo("france", teaches(other, lateTech)))
	refuse("unknown to the giver", 2, kernel.NotAble, proposeTo("england", teaches(sender, string(taught))))
	refuse("no such technology", 1, kernel.Malformed, proposeTo("france", teaches(sender, "alchemy")))
	refuse("a good offer", 1, kernel.Accepted, proposeTo("france", teaches(sender, string(taught))))
	refuse("accepted", 2, kernel.Accepted, acceptFrom("england", 1))
	if !s.Tech.Knows(two, taught) || !s.Tech.Knows(one, taught) {
		t.Error("the technology did not arrive, or the giver lost it")
	}
	// Now the other nation knows it. The proposer gets the same answer as before, and only the other one hears
	// of it.
	refuse("the same offer", 1, kernel.Accepted, proposeTo("france", teaches(sender, string(taught))))
	refuse("for one that knows it", 2, kernel.NotAble, acceptFrom("england", 2))

	for name, terms := range map[string]*pb.TreatyTerm{
		"no giver": teaches(0, "gunpowder"), "nothing": teaches(sender, ""), "no term": {},
	} {
		if o, err := decode(mustMarshal(t, proposeTo("france", terms))); err == nil {
			t.Errorf("%s: decoded as %v", name, o)
		}
	}
}

// oldSnapshot returns a match as version 3 or 4 of the format had it: without spies and the secret of
// combat, and in version 3 also without
// the market and technology before them. For version 3 nobody may recruit, because version 4 also added something to
// recruits.
func oldSnapshot(t *testing.T, m *Match, version byte) []byte {
	t.Helper()
	state, err := kernel.EncodeState(m.loop)
	if err != nil {
		t.Fatal(err)
	}
	state = beforeMinors(m.State(), state[:len(state)-addedSince(t, m, version)])
	data := append([]byte("IMPY"), 0, version)
	checksum := sha256.Sum256(state)
	packed := bytes.NewBuffer(append(data, checksum[:]...))
	w, err := flate.NewWriter(packed, flate.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(state); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return packed.Bytes()
}

func mustMarshal(t *testing.T, message proto.Message) []byte {
	t.Helper()
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// In a match of an older version the nations know the technologies of their start.
func TestOldSnapshotGetsTechnology(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Content = playersOnly()
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, m, 10)
	restored, err := Restore(oldSnapshot(t, m, 3), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	if !restored.State().Military.HasChance() {
		t.Error("the restored match has no luck")
	}
	again, err := Restore(oldSnapshot(t, m, 3), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, again) != hash(t, restored) {
		t.Error("the same snapshot gives different matches")
	}
	restored.State().Military.SetChanceFrom(kernel.Hash{1}) // The only thing that nobody can know any more.
	m.State().Military.SetChanceFrom(kernel.Hash{1})
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match differs from one that had technology all along")
	}
	steps(t, m, 301)
	steps(t, restored, 301)
	for seat := range kernel.Seat(kernel.MaxSeats) {
		a, _ := m.View(seat + 1)
		b, _ := restored.View(seat + 1)
		if len(b.GetTechnology().GetKnown()) == 0 || !bytes.Equal(mustMarshal(t, a), mustMarshal(t, b)) {
			t.Errorf("seat %d sees something else", seat+1)
		}
	}
}

func TestRestoreRefusesWrongTechnology(t *testing.T) {
	t.Parallel()
	m := duel(t)
	nation, _ := m.State().Nation(1)
	// Learned in a year that has not come.
	var learn func(key content.TechRef)
	learn = func(key content.TechRef) {
		x, _ := playersOnly().Techs.Get(string(key))
		for _, p := range x.Prerequisites {
			learn(p)
		}
		if err := m.State().Tech.Learn(299*43_200, nation, key); err != nil {
			t.Fatal(err)
		}
	}
	learn(lateTech)
	if _, err := Restore(snapshot(t, m), playersOnly()); !errors.Is(err, kernel.ErrEncoding) || !errors.Is(err, tech.ErrState) {
		t.Errorf("ahead of its time: %v, want ErrEncoding", err)
	}
	// Another match has other nations, which know other things.
	m = duel(t)
	config := fullMatch()
	config.Seats = map[kernel.Seat]string{1: "venice", 2: "ming_china"}
	stranger, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	m.State().Tech = stranger.State().Tech
	if _, err := Restore(snapshot(t, m), playersOnly()); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("the technology of other nations: %v, want ErrEncoding", err)
	}
}
