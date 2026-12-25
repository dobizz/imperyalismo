package world_test

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// landOf returns a province with an owner, and another nation.
func landOf(t *testing.T, w *world.World) (world.Province, world.NationID) {
	t.Helper()
	for p := range w.Provinces() {
		if p.Sea || p.Owner == 0 {
			continue
		}
		for n := range w.Nations() {
			if n.ID != p.Owner {
				return p, n.ID
			}
		}
	}
	t.Fatal("no province and another nation")
	return world.Province{}, 0
}

func TestOccupy(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	p, other := landOf(t, w)
	if p.Holder() != p.Owner {
		t.Errorf("the holder is %d", p.Holder())
	}
	if err := w.Occupy(p.ID, other, 7); err != nil {
		t.Fatal(err)
	}
	now, _ := w.Province(p.ID)
	if now.Holder() != other || now.Owner != p.Owner || now.Since != 7 {
		t.Errorf("occupied: %+v", now)
	}
	if got := w.Occupied(); !slices.Equal(got, []world.ProvinceID{p.ID}) {
		t.Errorf("occupied provinces: %v", got)
	}
	if err := w.Occupy(p.ID, 0, 9); err != nil {
		t.Fatal(err)
	}
	if got := w.Occupied(); len(got) != 0 {
		t.Errorf("occupied provinces after the end: %v", got)
	}
	if now, _ := w.Province(p.ID); now != p {
		t.Errorf("after the end: %+v", now)
	}

	var sea, empty world.ProvinceID
	for q := range w.Provinces() {
		if q.Sea {
			sea = q.ID
		}
		if !q.Sea && q.ID != p.ID {
			empty = q.ID
		}
	}
	if err := w.SetOwner(empty, 0); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		province world.ProvinceID
		occupier world.NationID
	}{
		"sea":            {sea, other},
		"no province":    {60_000, other},
		"no nation":      {p.ID, 200},
		"the owner":      {p.ID, p.Owner},
		"nobody owns it": {empty, other},
	} {
		if err := w.Occupy(tt.province, tt.occupier, 1); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// row is how one occupation is saved.
type row struct {
	province world.ProvinceID
	occupier world.NationID
	since    kernel.Tick
}

// written is a list of occupations as World.StateOccupation writes it, valid or not.
type written struct{ rows []row }

func (s *written) State(c *kernel.Coder) {
	kernel.CodeList(c, &s.rows, func(c *kernel.Coder, r *row) {
		kernel.CodeInt(c, &r.province)
		kernel.CodeInt(c, &r.occupier)
		kernel.CodeInt(c, &r.since)
	})
}

func TestOccupationsAreSaved(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	p, other := landOf(t, w)
	if err := w.Occupy(p.ID, other, 7); err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(newOccupationLoop(t, w))
	if err != nil {
		t.Fatal(err)
	}
	read := worldtest.New()
	if _, err := kernel.DecodeState(data, occupations{read}); err != nil {
		t.Fatal(err)
	}
	got, _ := read.Province(p.ID)
	want, _ := w.Province(p.ID)
	if got != want || !slices.Equal(slices.Collect(read.Provinces()), slices.Collect(w.Provinces())) {
		t.Errorf("read %+v, want %+v", got, want)
	}

	for name, rows := range map[string][]row{
		"twice":          {{p.ID, other, 1}, {p.ID, other, 1}},
		"no province":    {{0, other, 1}},
		"no occupier":    {{p.ID, 0, 1}},
		"a time before":  {{p.ID, other, -1}},
		"the owner":      {{p.ID, p.Owner, 1}},
		"unknown nation": {{p.ID, 200, 1}},
	} {
		loop, err := kernel.NewLoop([]byte("sixteen byte seed"), &written{rows})
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := kernel.DecodeState(data, occupations{worldtest.New()}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
