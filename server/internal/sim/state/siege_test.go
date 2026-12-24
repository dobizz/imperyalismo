package state

import (
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// shortSieges lets a plain town fall in two minutes.
func shortSieges(files fstest.MapFS) {
	file := files["balance/military.yaml"]
	file.Data = regexp.MustCompile(`(key: siege_ticks_town .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}600"))
}

// invasion is a match of England and France at war, with English units at a French town that is not the capital.
func invasion(t *testing.T) (*Match, world.Province) {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", shortSieges)
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	s := m.State()
	s.atWar = func(_, _ world.NationID) bool { return true }
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	n, _ := s.World.Nation(france)
	var at world.Province
	for p := range s.World.Provinces() {
		if p.Owner == france && p.ID != n.Capital {
			at = p
			break
		}
	}
	town, _ := s.World.Town(at.Town)
	addUnits(t, m, england, "pikemen", town.Hex, 4)
	if err := m.vision.Attach(s.World, s.books()); err != nil {
		t.Fatal(err)
	}
	return m, at
}

func sidesOf(t *testing.T, m *Match, seat kernel.Seat) []*pb.Siege {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetSieges()
}

func occupierSeen(t *testing.T, m *Match, seat kernel.Seat) (occupiers []string) {
	t.Helper()
	view, _ := m.View(seat)
	for _, run := range view.GetHexes() {
		if run.GetOccupier() != "" {
			occupiers = append(occupiers, run.GetOccupier())
		}
	}
	return occupiers
}

// A town falls in a match, both sides are told, a restored match carries on alike, and ceding the province ends
// the occupation and the sieges.
func TestSiegeInAMatch(t *testing.T) {
	t.Parallel()
	m, at := invasion(t)
	steps(t, m, 300)
	for seat := range kernel.Seat(2) {
		if got := sidesOf(t, m, seat+1); len(got) != 1 || got[0].GetProvince() != at.Key || got[0].GetBesieger() != "england" ||
			got[0].GetNeeded() != 600 || got[0].GetPace() != 100 {
			t.Fatalf("seat %d is told %v", seat+1, got)
		}
	}
	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	restored.State().atWar = m.State().atWar
	if hash(t, m) != hash(t, restored) {
		t.Fatal("the hash changed in the snapshot")
	}
	steps(t, m, 700)
	steps(t, restored, 700)
	if hash(t, m) != hash(t, restored) {
		t.Fatal("the restored match ran otherwise")
	}
	now, _ := m.State().World.Province(at.ID)
	if now.Occupier != nationAt(t, m, 1) || now.Owner != at.Owner || now.Since == 0 {
		t.Fatalf("province = %+v", now)
	}
	for seat := range kernel.Seat(2) {
		if got := occupierSeen(t, m, seat+1); !slices.Equal(got, []string{"england"}) || len(sidesOf(t, m, seat+1)) != 0 {
			t.Errorf("seat %d sees occupiers %v and sieges %v", seat+1, got, sidesOf(t, m, seat+1))
		}
	}
	occupied, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, m) != hash(t, occupied) {
		t.Error("the occupation changed in the snapshot")
	}

	if err := m.State().Cede(at.ID, nationAt(t, m, 1), m.Tick()); err != nil {
		t.Fatal(err)
	}
	if now, _ := m.State().World.Province(at.ID); now.Occupier != 0 || now.Since != 0 || now.Owner != nationAt(t, m, 1) {
		t.Errorf("after ceding: %+v", now)
	}
}

func TestCedeEndsSieges(t *testing.T) {
	t.Parallel()
	m, at := invasion(t)
	steps(t, m, 100)
	if err := m.State().Cede(at.ID, nationAt(t, m, 1), m.Tick()); err != nil {
		t.Fatal(err)
	}
	if got := slices.Collect(m.State().Military.Sieges()); len(got) != 0 {
		t.Errorf("sieges = %+v", got)
	}
}

// Version 7 ended before sieges and occupations. A match from then has none.
func TestReadsVersion7(t *testing.T) {
	t.Parallel()
	m := duel(t)
	data := encoded(t, m.State())
	added := len(encoded(t, sieges{m.State()})) - len(encoded(t, nothing{}))
	old := slices.Concat(data[:len(data)-chanceSize-added], data[len(data)-chanceSize:])
	s := blank(realContent())
	if _, err := kernel.DecodeOldState(7, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(slices.Collect(s.Military.Sieges())) != 0 {
		t.Error("the state differs")
	}
}
