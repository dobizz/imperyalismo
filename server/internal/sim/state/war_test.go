package state

import (
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const hour = kernel.Tick(kernel.Governance)

// declare starts a war between the nations of two seats, without a command.
func declare(t *testing.T, m *Match, a, b kernel.Seat) {
	t.Helper()
	if err := m.State().Wars.Declare(m.Tick(), nationAt(t, m, a), nationAt(t, m, b), true); err != nil {
		t.Fatal(err)
	}
}

func warCommand(nation string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: nation}}}
}

func peaceTerm() *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Peace{Peace: &pb.TreatyPeace{}}}
}

// shortTransfer lets an occupied province change hands after one hour, the least that the content can say.
func shortTransfer(files fstest.MapFS) {
	file := files["balance/military.yaml"]
	file.Data = regexp.MustCompile(`(key: occupation_transfer_hours .*\n\s*value: )\d+`).
		ReplaceAll(file.Data, []byte("${1}1"))
}

// frontier is a match of England, France and Venice at peace, with English units at a French town that is not
// the capital. A town falls in two minutes, and changes hands after an hour.
func frontier(t *testing.T) (*Match, world.Province) {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", shortSieges, shortTransfer)
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", 3: "venice"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	s := m.State()
	france := nationAt(t, m, 2)
	n, _ := s.World.Nation(france)
	var at world.Province
	for p := range s.World.Provinces() {
		if p.Owner == france && p.ID != n.Capital {
			at = p
			break
		}
	}
	for seat := range kernel.Seat(3) {
		setMoney(t, m, nationAt(t, m, seat+1), 100_000_000)
	}
	addUnits(t, m, nationAt(t, m, 1), "pikemen", townAt(t, m, at.ID), 4)
	reattach(t, m)
	return m, at
}

func reattach(t *testing.T, m *Match) {
	t.Helper()
	if err := m.vision.Attach(m.State().World, m.State().books()); err != nil {
		t.Fatal(err)
	}
}

func townAt(t *testing.T, m *Match, id world.ProvinceID) world.Hex {
	t.Helper()
	p, _ := m.State().World.Province(id)
	town, ok := m.State().World.Town(p.Town)
	if !ok {
		t.Fatalf("no town in %d", id)
	}
	return town.Hex
}

func atID(t *testing.T, m *Match, id world.ProvinceID) world.Province {
	t.Helper()
	p, ok := m.State().World.Province(id)
	if !ok {
		t.Fatalf("no province %d", id)
	}
	return p
}

func warfare(t *testing.T, m *Match, seat kernel.Seat) *pb.Warfare {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetWarfare()
}

func occupations(t *testing.T, m *Match, seat kernel.Seat) []*pb.Occupation {
	t.Helper()
	view, _ := m.View(seat)
	return view.GetOccupations()
}

// proposePeace has a seat propose peace to another and returns the number of the proposal.
func proposePeace(t *testing.T, m *Match, from, to kernel.Seat, more ...*pb.TreatyTerm) uint32 {
	t.Helper()
	key := func(seat kernel.Seat) string {
		n, _ := m.State().World.Nation(nationAt(t, m, seat))
		return n.Key
	}
	if got := send(t, m, from, proposeTo(key(to), append(more, peaceTerm())...)); got != kernel.Accepted {
		t.Fatalf("propose peace: %d", got)
	}
	list := m.State().Treaties.Of(nationAt(t, m, from))
	return list[len(list)-1].Number
}

// fallen is a frontier at the moment at which the French town has fallen to England at war.
func fallen(t *testing.T) (m *Match, at world.Province) {
	t.Helper()
	m, at = frontier(t)
	if got := send(t, m, 1, warCommand("france")); got != kernel.Accepted {
		t.Fatalf("declare war: %d", got)
	}
	declared := m.Tick()
	for atID(t, m, at.ID).Occupier == 0 {
		if m.Tick() > declared+1000 {
			t.Fatal("the town does not fall")
		}
		steps(t, m, m.Tick()+1)
	}
	return m, atID(t, m, at.ID)
}

// The check of task P5-10: without war an order to attack is refused and no town is besieged. With war a town
// falls after exactly its siege time, and the province changes hands at exactly the tick 48 hours later (here
// one hour), not one before.
func TestWarTownAndTransfer(t *testing.T) {
	t.Parallel()
	m, at := frontier(t)
	addUnits(t, m, nationAt(t, m, 2), "pikemen", townAt(t, m, at.ID).Neighbours()[0], 1)
	steps(t, m, 2)
	own, theirs := unitIDs(t, m, 1, "england"), unitIDs(t, m, 1, "france")
	if got := send(t, m, 1, attackCommand(theirs[0], own[0])); got != kernel.NotAble {
		t.Errorf("attack in peace: %d", got)
	}
	if got := send(t, m, 1, attackCommand(12345, own[0])); got != kernel.InvalidTarget {
		t.Errorf("attack on nothing: %d", got)
	}
	steps(t, m, 700)
	if len(slices.Collect(m.State().Military.Sieges())) != 0 || warfare(t, m, 1) != nil {
		t.Fatal("war without a declaration")
	}
	// The French unit would fight and relieve, so it goes.
	w := m.State().World
	for u := range w.Units() {
		if u.Owner == nationAt(t, m, 2) {
			if err := w.RemoveUnit(u.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	if got := send(t, m, 1, warCommand("france")); got != kernel.Accepted {
		t.Fatalf("declare war: %d", got)
	}
	// The command ran in the last tick, and the siege began in it.
	began := m.Tick()
	steps(t, m, began+599)
	if p := atID(t, m, at.ID); p.Occupier != 0 {
		t.Fatalf("fell before its time: %+v", p)
	}
	steps(t, m, began+600)
	p := atID(t, m, at.ID)
	if p.Occupier != nationAt(t, m, 1) || p.Since != began+600 {
		t.Fatalf("province = %+v, want to fall at %d", p, began+600)
	}
	transfer := uint32(p.Since + hour) //nolint:gosec // Small.
	for seat, occupying := range map[kernel.Seat]bool{1: true, 2: false} {
		got := occupations(t, m, seat)
		if len(got) != 1 || got[0].GetOccupying() != occupying || got[0].GetProvince() != p.Key || got[0].GetTransferTick() != transfer {
			t.Errorf("seat %d sees %v", seat, got)
		}
	}
	if got := occupations(t, m, 3); got != nil {
		t.Errorf("a third nation sees %v", got)
	}

	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Match{m, restored} {
		steps(t, x, p.Since+hour-1)
		if now := atID(t, x, at.ID); now.Owner != at.Owner || now.Occupier == 0 {
			t.Fatalf("changed hands early: %+v", now)
		}
		steps(t, x, p.Since+hour)
		if now := atID(t, x, at.ID); now.Owner != nationAt(t, x, 1) || now.Occupier != 0 || now.Since != 0 {
			t.Fatalf("province = %+v", now)
		}
		if len(occupations(t, x, 1)) != 0 || len(occupations(t, x, 2)) != 0 {
			t.Error("an occupation is left in a view")
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match ran otherwise")
	}
	// England took it by conquest, so France has a cause from now on.
	steps(t, m, m.Tick()+1)
	if got := warfare(t, m, 2).GetCauses(); !slices.Equal(got, []string{"england"}) {
		t.Errorf("causes of France = %v", got)
	}
}

// Peace one tick before the transfer keeps the province. It ends the occupation, the sieges and the attacks,
// starts a truce, moves the money that was promised with it, and drops the other offers of peace.
func TestPeaceBeforeTransfer(t *testing.T) {
	t.Parallel()
	m, at := fallen(t)
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	number := proposePeace(t, m, 2, 1, pays(sender, 5000, 0))
	proposePeace(t, m, 1, 2, pays(sender, 700, 0))
	balance := func(n world.NationID) kernel.Quantity {
		return m.State().Ledger.Balance(economy.NationAccount(n), economy.Money)
	}
	steps(t, m, at.Since+hour-1-kernel.MinDelay)
	before := [2]kernel.Quantity{balance(england), balance(france)}
	if got := send(t, m, 1, acceptFrom("france", number)); got != kernel.Accepted {
		t.Fatalf("accept: %d", got)
	}
	if m.Tick() != at.Since+hour-1 {
		t.Fatalf("tick %d", m.Tick())
	}
	// England gets the 700 of its own offer back and the 5,000 of France. Its upkeep is paid on the minute.
	// Taxes and upkeep move a little besides.
	if gain := balance(england) - before[0]; gain < 5000 {
		t.Errorf("England gains %d", gain)
	}
	for _, a := range m.State().Ledger.Accounts() {
		if a.Kind() == economy.KindEscrow && m.State().Ledger.Balance(a, economy.Money) != 0 {
			t.Error("money is still set aside")
		}
	}
	if err := m.State().Ledger.Check(); err != nil {
		t.Fatal(err)
	}
	steps(t, m, at.Since+2*hour)
	if now := atID(t, m, at.ID); now.Owner != france || now.Occupier != 0 {
		t.Errorf("province = %+v", now)
	}
	if m.State().Wars.AtWar(england, france) || len(m.State().Treaties.Of(england)) != 0 {
		t.Error("the war or an offer is left")
	}
	if got := slices.Collect(m.State().Military.Sieges()); len(got) != 0 {
		t.Errorf("sieges = %v", got)
	}
	got := warfare(t, m, 1)
	if len(got.GetWars()) != 0 || len(got.GetTruces()) != 1 || got.GetTruces()[0].GetNation() != "france" {
		t.Errorf("England sees %v", got)
	}
	if got := send(t, m, 1, warCommand("france")); got != kernel.NotAble {
		t.Errorf("war during a truce: %d", got)
	}
	causes := m.State().Relations.RelationCauses(england, france)
	if !slices.ContainsFunc(causes, func(p diplomacy.Points) bool { return p.Cause == diplomacy.PeaceSigned }) {
		t.Errorf("causes = %v", causes)
	}
	truce := m.State().Wars.Truces(england, m.Tick())[0]
	if truce.Until != at.Since+hour-1+48*hour {
		t.Errorf("the truce ends at %d", truce.Until)
	}
}

func TestDeclarationsThatAreRefused(t *testing.T) {
	t.Parallel()
	m, _ := frontier(t)
	for _, tt := range []struct {
		name, nation string
		want         kernel.Result
	}{
		{"oneself", "england", kernel.InvalidTarget},
		{"outside the match", "portugal", kernel.InvalidTarget},
		{"no such nation", "atlantis", kernel.InvalidTarget},
		{"no nation", "", kernel.Malformed},
		{"venice", "venice", kernel.Accepted},
		{"venice again", "venice", kernel.NotAble},
	} {
		if got := send(t, m, 1, warCommand(tt.nation)); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
	// War is mutual, and the other cannot declare it either.
	if got := send(t, m, 3, warCommand("england")); got != kernel.NotAble {
		t.Errorf("declare back: %d", got)
	}
}

// Without a cause a declaration costs reputation and raises unrest, but not of occupied provinces, and never to
// a rebellion. With one it costs only the relation. The nation knows beforehand which it is.
func TestCauseAndUnrest(t *testing.T) {
	t.Parallel()
	m, at := frontier(t)
	s := m.State()
	england, france, venice := nationAt(t, m, 1), nationAt(t, m, 2), nationAt(t, m, 3)
	steps(t, m, 1)
	if got := warfare(t, m, 1); got != nil {
		t.Fatalf("England has causes: %v", got)
	}
	n, _ := s.World.Nation(england)
	var occupied world.ProvinceID
	for p := range s.World.Provinces() {
		if p.Owner == england && p.ID != n.Capital {
			occupied = p.ID
			break
		}
	}
	if err := s.World.Occupy(occupied, venice, 0); err != nil {
		t.Fatal(err)
	}
	s.Economy.SetUnrest(s.World, n.Capital, 95)
	if got := send(t, m, 1, warCommand("france")); got != kernel.Accepted {
		t.Fatal(got)
	}
	if r, _ := s.Relations.Reputation(england); r != 55 {
		t.Errorf("reputation = %d, want 55", r)
	}
	if r, _ := s.Relations.Relation(england, france); r != -100 {
		t.Errorf("relation = %d, want -100", r)
	}
	for p := range s.World.Provinces() {
		if p.Owner != england {
			continue
		}
		want := 10
		switch p.ID {
		case n.Capital:
			want = 99
		case occupied:
			want = 0
		}
		if got := s.Economy.Unrest(p.ID); got != want {
			t.Errorf("province %d has unrest %d, want %d", p.ID, got, want)
		}
	}
	view := warfare(t, m, 2)
	if len(view.GetWars()) != 1 || view.GetWars()[0].GetWithCause() || view.GetWars()[0].GetAggressor() != "england" {
		t.Errorf("France sees %v", view)
	}
	// Venice sees the war too, and nothing about truces or causes of others.
	if got := warfare(t, m, 3); len(got.GetWars()) != 1 || got.GetTruces() != nil || got.GetCauses() != nil {
		t.Errorf("Venice sees %v", got)
	}

	// A broken treaty is a cause for a while, and only for the one that was wronged.
	if got := send(t, m, 3, proposeTo("france", pays(sender, 1, 100))); got != kernel.Accepted {
		t.Fatal(got)
	}
	if got := send(t, m, 2, acceptFrom("venice", 1)); got != kernel.Accepted {
		t.Fatal(got)
	}
	if got := send(t, m, 3, breakWith("france", 1)); got != kernel.Accepted {
		t.Fatal(got)
	}
	steps(t, m, m.Tick()+1)
	if got := warfare(t, m, 2).GetCauses(); !slices.Equal(got, []string{"venice"}) {
		t.Errorf("causes of France = %v", got)
	}
	if got := warfare(t, m, 3).GetCauses(); got != nil {
		t.Errorf("causes of Venice = %v", got)
	}
	before, _ := s.Relations.Reputation(france)
	if got := send(t, m, 2, warCommand("venice")); got != kernel.Accepted {
		t.Fatal(got)
	}
	if after, _ := s.Relations.Reputation(france); after != before || s.Economy.Unrest(at.ID) != 0 {
		t.Errorf("a war with a cause cost reputation or unrest: %d, %d", after, s.Economy.Unrest(at.ID))
	}
	if !warfare(t, m, 1).GetWars()[1].GetWithCause() {
		t.Errorf("wars = %v", warfare(t, m, 1).GetWars())
	}
}

// A declaration breaks every treaty between the two for one penalty, lapses their open proposals, gives back
// what was set aside, and closes their trade. During the war only treaties with peace can be proposed.
func TestWarAndTreaties(t *testing.T) {
	t.Parallel()
	m, _ := frontier(t)
	s := m.State()
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	total := func() kernel.Quantity {
		sum := kernel.Quantity(0)
		for _, a := range s.Ledger.Accounts() {
			sum += s.Ledger.Balance(a, economy.Money)
		}
		return sum
	}
	for i := range 2 { // Two treaties in force, with payments that wait, and an open proposal of each side.
		if got := send(t, m, 1, proposeTo("france", pays(sender, 10, 50))); got != kernel.Accepted {
			t.Fatal(got)
		}
		if got := send(t, m, 2, acceptFrom("england", uint32(i)+1)); got != kernel.Accepted { //nolint:gosec // Small.
			t.Fatal(got)
		}
	}
	if got := send(t, m, 1, proposeTo("france", pays(sender, 1000, 0))); got != kernel.Accepted {
		t.Fatal(got)
	}
	if got := send(t, m, 2, proposeTo("england", pays(sender, 2000, 0))); got != kernel.Accepted {
		t.Fatal(got)
	}
	money := total()
	if got := send(t, m, 1, warCommand("france")); got != kernel.Accepted {
		t.Fatal(got)
	}
	if list := s.Treaties.Of(england); len(list) != 0 {
		t.Errorf("treaties left: %+v", list)
	}
	if got := total(); got != money {
		t.Errorf("money changed from %d to %d", money, got)
	}
	if r, _ := s.Relations.Reputation(england); r != 70-20-15 {
		t.Errorf("reputation = %d, want one penalty for the treaties and one for the war", r)
	}
	if !s.tradeClosed(england, france) || !s.tradeClosed(france, england) || s.tradeClosed(england, nationAt(t, m, 3)) {
		t.Error("trade is wrong")
	}
	if got := send(t, m, 1, proposeTo("france", pays(sender, 1, 0))); got != kernel.NotAble {
		t.Errorf("a treaty in war: %d", got)
	}
	if got := send(t, m, 1, proposeTo("venice", peaceTerm())); got != kernel.NotAble {
		t.Errorf("peace without war: %d", got)
	}
	if got := send(t, m, 1, proposeTo("france", peaceTerm(), peaceTerm())); got != kernel.Malformed {
		t.Errorf("peace twice: %d", got)
	}
	number := proposePeace(t, m, 1, 2)
	if got := send(t, m, 2, acceptFrom("england", number)); got != kernel.Accepted {
		t.Fatal(got)
	}
	if s.tradeClosed(england, france) {
		t.Error("trade is still closed")
	}
	// Peace shows nothing of the treaty to others.
	if got := send(t, m, 2, proposeTo("england", pays(sender, 1, 0))); got != kernel.Accepted {
		t.Errorf("a treaty in peace: %d", got)
	}
}

// A town that is taken from its occupier goes back to the owner unless the taker is at war with it too. Then
// the taker becomes the occupier, and the time starts anew.
func TestOccupationWithThree(t *testing.T) {
	t.Parallel()
	for name, atWarWithOwner := range map[string]bool{"at war with the owner": true, "at peace with the owner": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, at := fallen(t)
			w := m.State().World
			town := townAt(t, m, at.ID)
			for u := range w.Units() { // The first occupier moves on.
				if err := w.RemoveUnit(u.ID); err != nil {
					t.Fatal(err)
				}
			}
			addUnits(t, m, nationAt(t, m, 3), "pikemen", town, 4)
			reattach(t, m)
			declare(t, m, 3, 1)
			if atWarWithOwner {
				declare(t, m, 3, 2)
			}
			before := at.Since
			steps(t, m, m.Tick()+700)
			now := atID(t, m, at.ID)
			switch {
			case atWarWithOwner && (now.Occupier != nationAt(t, m, 3) || now.Since <= before):
				t.Errorf("province = %+v", now)
			case !atWarWithOwner && (now.Occupier != 0 || now.Owner != at.Owner):
				t.Errorf("province = %+v", now)
			}
		})
	}
}

// A nation without a province can be at war, make peace and declare war. Its last province goes like any other.
func TestNationWithoutProvinces(t *testing.T) {
	t.Parallel()
	m, _ := frontier(t)
	s := m.State()
	france := nationAt(t, m, 2)
	for p := range s.World.Provinces() {
		if p.Owner == france {
			if err := s.Cede(p.ID, 0, m.Tick()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := send(t, m, 2, warCommand("england")); got != kernel.Accepted {
		t.Fatal(got)
	}
	steps(t, m, m.Tick()+kernel.Tick(kernel.Governance)+1)
	number := proposePeace(t, m, 2, 1)
	if got := send(t, m, 1, acceptFrom("france", number)); got != kernel.Accepted {
		t.Fatal(got)
	}
	if got := send(t, m, 2, warCommand("venice")); got != kernel.Accepted {
		t.Fatal(got)
	}
	steps(t, m, m.Tick()+2*kernel.Tick(kernel.Economy))
	if _, err := restore(snapshot(t, m), s.World.Content(), decode); err != nil {
		t.Fatal(err)
	}
}

// makeBankrupt runs the economy of a nation that cannot pay its army, at ticks far apart, until it is bankrupt.
func makeBankrupt(t *testing.T, m *Match, seat kernel.Seat) {
	t.Helper()
	s, nation := m.State(), nationAt(t, m, seat)
	setMoney(t, m, nation, 0)
	n, _ := s.World.Nation(nation)
	addUnits(t, m, nation, "pikemen", townAt(t, m, n.Capital), 300)
	tick := kernel.Tick(kernel.Economy)
	for i := 0; s.Economy.Finances(s.Ledger, nation).Stage < economy.Insolvent; i++ {
		if i > 10_000 {
			t.Fatal("it stays solvent")
		}
		if err := s.Economy.Run(s.World, s.Ledger, tick); err != nil {
			t.Fatal(err)
		}
		tick += kernel.Tick(kernel.Economy)
	}
	if err := s.Economy.Run(s.World, s.Ledger, tick+25*hour); err != nil {
		t.Fatal(err)
	}
	if s.Economy.Finances(s.Ledger, nation).Stage != economy.Bankrupt {
		t.Fatal("it is not bankrupt")
	}
}

// A bankrupt nation cannot declare war, its wars go on, and it gains no land: at the time of the transfer its
// occupation ends instead.
func TestBankruptNationAndWar(t *testing.T) {
	t.Parallel()
	m, at := fallen(t)
	makeBankrupt(t, m, 1)
	if got := send(t, m, 1, warCommand("venice")); got != kernel.NotAble {
		t.Errorf("declare: %d", got)
	}
	if got := send(t, m, 3, warCommand("england")); got != kernel.Accepted {
		t.Errorf("declare on the bankrupt: %d", got)
	}
	if err := m.State().transferOccupied(at.Since + hour); err != nil {
		t.Fatal(err)
	}
	if now := atID(t, m, at.ID); now.Owner != at.Owner || now.Occupier != 0 {
		t.Errorf("province = %+v", now)
	}
	if !m.State().Wars.AtWar(nationAt(t, m, 1), nationAt(t, m, 2)) {
		t.Error("the war is over")
	}
}

// What gives a nation a cause follows only from what it knows of who owns what.
func TestClaimsFollowKnowledge(t *testing.T) {
	t.Parallel()
	m, at := frontier(t)
	s := m.State()
	france, venice := nationAt(t, m, 2), nationAt(t, m, 3)
	cause := func() bool { return s.hasCause(m.Tick(), france, venice) }
	if cause() {
		t.Fatal("a cause from the start")
	}
	// Venice takes a province of the start and one that it conquers, out of the sight of France or not.
	s.Wars.Conquered(france, venice, at.ID)
	if err := s.Cede(at.ID, venice, m.Tick()); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if !cause() {
		t.Error("no cause after the conquest")
	}
	// France has it again, which ends the claim.
	if err := s.Cede(at.ID, france, m.Tick()); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if cause() {
		t.Error("a cause for land of its own")
	}
}

// Version 8 had no wars.
func TestReadsVersion8(t *testing.T) {
	t.Parallel()
	m := duel(t)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn9(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(8, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || s.Wars.Any() {
		t.Error("the state differs")
	}
}

// The balance numbers of the design: an occupation of 48 hours moves a province.
func TestTransferTakes48Hours(t *testing.T) {
	t.Parallel()
	m := duel(t)
	if got := m.State().Wars.TransferAfter(); got != 48*hour {
		t.Errorf("transfer after %d ticks", got)
	}
}
