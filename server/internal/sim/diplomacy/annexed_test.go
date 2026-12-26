package diplomacy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
)

func annalBytes(t *testing.T, a *Annals) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), a)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAnnals(t *testing.T) {
	s := newSalon(t)
	var a Annals
	third, first := Annexed{3, 2, 90, 10}, Annexed{1, 2, 95, 20}
	s.must(a.Record(third))
	s.must(a.Record(first))
	if err := a.Record(Annexed{3, 1, 99, 30}); !errors.Is(err, ErrAnnexed) {
		t.Errorf("annexed twice: %v", err)
	}
	if !a.Has(1) || a.Has(2) || !a.Has(3) || a.Len() != 2 || !slices.Equal(slices.Collect(a.All()), []Annexed{first, third}) {
		t.Errorf("%+v", a)
	}
	if missing := kerneltest.Unencoded(&a, func() []byte { return annalBytes(t, &a) }); len(missing) != 0 {
		t.Errorf("not encoded: %v", missing)
	}
	for p := range s.w.Provinces() {
		if p.Owner == 1 || p.Owner == 3 {
			s.must(s.w.SetOwner(p.ID, 2))
		}
	}
	s.must(a.Validate(s.w))
	for name, list := range map[string][]Annexed{
		"minor":          {{s.a, 2, 90, 10}},
		"by a minor one": {{1, s.a, 90, 10}},
		"by itself":      {{1, 1, 90, 10}},
		"before all":     {{1, 2, 90, -1}},
		"before since":   {{1, 2, 9, 10}},
		"twice":          {first, first},
		"unordered":      {third, first},
		"with land":      {{2, 1, 90, 10}},
	} {
		if err := (&Annals{list}).Validate(s.w); !errors.Is(err, ErrAnnexed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p, _ := s.w.Province(1)
	town, _ := s.w.Town(p.Town)
	if _, err := s.w.AddUnit(1, "pikemen", town.Hex); err != nil {
		t.Fatal(err)
	}
	if err := a.Validate(s.w); !errors.Is(err, ErrAnnexed) {
		t.Errorf("with a unit: %v", err)
	}
}

func TestWithdrawFromCourts(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 50))
	s.must(s.x.SetSubsidy(2, s.a, 50))
	s.hours(3)
	s.x.Withdraw(1)
	if got := s.suit(1, s.a); got.Subsidy != 0 || got.Favour != 0 {
		t.Errorf("left: %+v", got)
	}
	if got := s.suit(2, s.a); got.Subsidy != 50 || got.Favour == 0 {
		t.Errorf("another nation lost: %+v", got)
	}
}

func TestForgetDuties(t *testing.T) {
	d := newDesk(t)
	x := d.duties
	x.Notify(alice, bruno, 60, 0)
	x.Notify(bruno, clara, 50, 0)
	x.Call(1, alice, bruno, clara, true)
	x.Call(1, bruno, clara, 9, true)
	x.Forget(alice)
	if x.Notified(alice, bruno) || !x.Notified(bruno, clara) || x.Called(alice, bruno, clara) || !x.Called(bruno, clara, 9) {
		t.Error("the wrong duties are gone")
	}
	revision := x.Revision()
	x.Forget(clara)
	if len(x.Notices(bruno))+len(x.Calls(clara)) != 0 || x.Revision() == revision {
		t.Error("something is left")
	}
}
