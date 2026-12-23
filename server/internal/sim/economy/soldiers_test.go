package economy

import (
	"errors"
	"math"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestEnlist(t *testing.T) {
	g := newLab(t)
	_, capital := g.home("ming_china")
	p := g.e.province(capital)
	for _, tt := range []struct {
		laborers, artisans, people kernel.Quantity
		want                       bool
	}{
		{3000, 0, 2000, true}, // One unit of people must stay.
		{2999, 0, 2000, false},
		{2000, 1000, 2000, true},
		{1999, 9000, 2000, false}, // Artisans do not join.
		{3000, 0, 0, true},
		{3000, 0, -1, false},
	} {
		p.laborers, p.artisans = tt.laborers, tt.artisans
		left := tt.laborers
		if tt.want {
			left -= tt.people
		}
		if got := g.e.Enlist(capital, tt.people); got != tt.want || p.laborers != left || p.artisans != tt.artisans {
			t.Errorf("%+v: Enlist() = %v, %d laborers left", tt, got, p.laborers)
		}
	}
	if g.e.Enlist(0, 0) || g.e.Enlist(world.ProvinceID(math.MaxUint16), 0) {
		t.Error("people of a missing province joined")
	}
}

func TestDischarge(t *testing.T) {
	g := newLab(t)
	_, capital := g.home("ming_china")
	g.e.province(capital).masters = math.MaxInt64 - 1000
	if err := g.e.Discharge(capital, 1000); err != nil || g.e.People(capital).Laborers != 1000 {
		t.Errorf("Discharge() = %v, people %+v", err, g.e.People(capital))
	}
	if err := g.e.Discharge(capital, 1); !errors.Is(err, kernel.ErrOverflow) {
		t.Errorf("too many people: %v, want ErrOverflow", err)
	}
}
