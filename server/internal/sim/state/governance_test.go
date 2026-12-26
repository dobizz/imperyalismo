package state

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// outland returns a province of a nation that is not its capital.
func outland(t *testing.T, m *Match, nation world.NationID) world.Province {
	t.Helper()
	w := m.State().World
	n, _ := w.Nation(nation)
	for p := range w.Provinces() {
		if p.Owner == nation && p.ID != n.Capital {
			return p
		}
	}
	t.Fatal("no province")
	return world.Province{}
}

// swell gives the capital of a nation so many people that the nation is far overextended.
func swell(t *testing.T, m *Match, nation world.NationID) {
	t.Helper()
	n, _ := m.State().World.Nation(nation)
	if err := m.State().Economy.Discharge(n.Capital, 200*kernel.One); err != nil {
		t.Fatal(err)
	}
}

func provinceView(v *pb.ViewSnapshot, key string) *pb.ProvinceEconomy {
	for _, p := range v.GetEconomy().GetProvinces() {
		if p.GetProvince() == key {
			return p
		}
	}
	return nil
}

func TestProvinceRebelsAtTheHour(t *testing.T) {
	t.Parallel()
	m := duel(t)
	england, _ := m.State().Nation(1)
	s := m.State()
	n, _ := s.World.Nation(england)
	land := outland(t, m, england)
	swell(t, m, england)
	for _, id := range []world.ProvinceID{land.ID, n.Capital} {
		if !s.Economy.SetUnrest(s.World, id, 99) {
			t.Fatal("no unrest")
		}
	}
	// Only one province rebels in an hour, so see to it that it is this one.
	for p := range s.World.Provinces() {
		if p.Owner == england && p.ID != n.Capital && p.ID != land.ID {
			s.Economy.SetUnrest(s.World, p.ID, 0)
		}
	}
	steps(t, m, kernel.Tick(kernel.Governance)-1)
	if at, _ := s.World.Province(land.ID); at.Owner != england {
		t.Fatal("it rebelled too early")
	}
	before, _ := m.View(1)
	if got := provinceView(before, land.Key); got.GetUnrest() != 99 || got.GetUnrestPerHour() < 1 {
		t.Fatalf("before: %v", got)
	}
	if g := before.GetEconomy().GetGovernance(); g.GetOverextensionPercent() < 10 || g.GetTaxEfficiencyPercent() >= 100 {
		t.Fatalf("governance = %v", g)
	}
	feed, _ := m.Feed(1)
	feed.Next()
	steps(t, m, kernel.Tick(kernel.Governance))
	if at, _ := s.World.Province(land.ID); at.Owner != 0 {
		t.Fatalf("it belongs to %d", at.Owner)
	}
	if got := s.Economy.Unrest(n.Capital); got != 99 {
		t.Errorf("the capital holds %d", got)
	}
	if got := s.Economy.Unrest(land.ID); got != 0 || s.Economy.Population(land.ID) == 0 || len(s.Economy.Buildings(land.ID)) == 0 {
		t.Errorf("the rebel province has unrest %d, or lost its people or buildings", got)
	}
	update := feed.Next()
	if !slices.Contains(update.GetViewDelta().GetEconomy().GetLostProvinces(), land.Key) {
		t.Errorf("the loser is sent %v", update)
	}
	after, _ := m.View(1)
	if provinceView(after, land.Key) != nil {
		t.Error("the loser still has it")
	}
}

// ledgerData is the whole state of the ledger of a match.
func ledgerData(t *testing.T, m *Match) []byte {
	t.Helper()
	data, err := m.State().Ledger.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Losing a province moves the same goods and money as cancelling all that was ordered there, and nothing
// else.
func TestRebellionNeitherMakesNorDestroys(t *testing.T) {
	t.Parallel()
	m := duel(t)
	england, _ := m.State().Nation(1)
	land := outland(t, m, england)
	for _, asset := range []economy.Asset{economy.Money, "timber", "lumber", "paper", "arms", "tools"} {
		give(t, m, england, asset, 10_000_000)
	}
	if got := sendAll(t, m, 1,
		queueCommand(land.Key, "fort", ""), queueCommand(land.Key, "governor_seat", ""), trainCommand(land.Key, 2, 0),
		prospectCommand(land.Key), recruitCommand(land.Key, "pikemen"),
	); !slices.Equal(got, slices.Repeat([]kernel.Result{kernel.Accepted}, 5)) {
		t.Fatalf("results = %v", got)
	}
	steps(t, m, 900)
	if q := m.State().Military.Queue(land.ID); len(q) != 1 || q[0].People == 0 {
		t.Fatalf("the recruits are not under way: %+v", q)
	}
	other, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	s, o := m.State(), other.State()
	if err := s.Cede(land.ID, 0, m.Tick()); err != nil {
		t.Fatal(err)
	}
	for _, q := range o.Economy.Queue(land.ID) {
		if err := o.Economy.CancelBuilding(o.Ledger, land.ID, q.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.Economy.CancelProspecting(o.Ledger, land.ID); err != nil {
		t.Fatal(err)
	}
	for _, r := range o.Military.Queue(land.ID) {
		if err := o.Military.Cancel(o.Economy, o.Ledger, land.ID, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(ledgerData(t, m), ledgerData(t, other)) {
		t.Error("the ledger differs from that of cancelling")
	}
	if a, b := s.Economy.Population(land.ID), o.Economy.Population(land.ID); a != b {
		t.Errorf("%d people, want %d", a, b)
	}
	if err := s.Ledger.Check(); err != nil {
		t.Fatal(err)
	}
	if len(s.Economy.Queue(land.ID))+len(s.Military.Queue(land.ID)) != 0 || s.Economy.Prospecting(england, land.ID) {
		t.Error("orders remain")
	}
}

func TestCede(t *testing.T) {
	t.Parallel()
	m := duel(t)
	s := m.State()
	england, _ := s.Nation(1)
	france, _ := s.Nation(2)
	land := outland(t, m, england)
	town, _ := s.World.Town(land.Town)
	ship, err := s.World.AddUnit(england, "merchant_ships", town.Hex)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, m, 300)
	for name, got := range map[string]error{
		"a sea zone": s.Cede(seaZone(t, s.World), france, 300), "no province": s.Cede(0, france, 300),
		"no nation": s.Cede(land.ID, 99, 300),
	} {
		if got == nil {
			t.Errorf("%s: ceded", name)
		}
	}
	if err := s.Cede(land.ID, england, 300); err != nil || s.Economy.Report(s.World, s.Ledger, england).Provinces == nil {
		t.Fatalf("to its own owner: %v", err)
	}
	load := s.Economy.Governance(s.World, france).Load
	if err := s.Cede(land.ID, france, 300); err != nil {
		t.Fatal(err)
	}
	if got := s.Economy.Governance(s.World, france).Load; got <= load {
		t.Errorf("load %d, was %d", got, load)
	}
	if _, ok := s.World.Unit(ship); !ok {
		t.Error("the ship is gone")
	}
	// The old owner can order nothing there, and the new one can.
	if got := sendAll(t, m, 1, queueCommand(land.Key, "fort", "")); got[0] == kernel.Accepted {
		t.Errorf("the old owner builds: %v", got)
	}
	if got := sendAll(t, m, 2, queueCommand(land.Key, "fort", "")); got[0] != kernel.Accepted {
		t.Errorf("the new owner: %v", got)
	}
	view, _ := m.View(2)
	if got := provinceView(view, land.Key); got.GetLoadNew() != 10 || got.GetUnrest() != 0 {
		t.Errorf("the new owner sees %v", got)
	}
	if view, _ := m.View(1); provinceView(view, land.Key) != nil {
		t.Error("the old owner still has it")
	}
	steps(t, m, 601)
	if hash(t, m) != hash(t, mustRestore(t, snapshot(t, m))) {
		t.Error("a restored match differs")
	}
	// A day later it is not new.
	steps(t, m, 24*kernel.Tick(kernel.Governance)+600)
	view, _ = m.View(2)
	if got := provinceView(view, land.Key); got == nil || got.GetLoadNew() != 0 {
		t.Errorf("after a day: %v", got)
	}
}

func seaZone(t *testing.T, w *world.World) world.ProvinceID {
	t.Helper()
	for p := range w.Provinces() {
		if p.Sea {
			return p.ID
		}
	}
	t.Fatal("no sea")
	return 0
}

func mustRestore(t *testing.T, data []byte) *Match {
	t.Helper()
	m, err := Restore(data, playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A match of version 5 had no unrest and no new provinces.
func TestReadsVersion5(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	state, err := kernel.EncodeState(m.loop)
	if err != nil {
		t.Fatal(err)
	}
	s := m.State()
	added := len(encoded(t, governance{s.Economy})) + len(encoded(t, embassies{s.Treaties})) +
		len(encoded(t, shortages{s.Military})) - 3*len(encoded(t, nothing{})) + addedIn8(t, s)
	chance := len(state) - chanceSize
	old := beforeMinors(s, slices.Concat(state[:chance-added], state[chance:]))
	sum := sha256.Sum256(old)
	packed := bytes.NewBuffer(append([]byte{'I', 'M', 'P', 'Y', 0, 5}, sum[:]...))
	w, err := flate.NewWriter(packed, flate.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(old); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	restored := mustRestore(t, packed.Bytes())
	forgetTaxes(t, m)
	if hash(t, restored) != hash(t, m) {
		t.Error("the matches differ")
	}
}
