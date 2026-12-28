package kerneltest_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

var errBroken = errors.New("broken")

type loop = kernel.Loop[*world.World]

func newLoop(systems ...kernel.System[*world.World]) (*loop, error) {
	w := worldtest.New()
	for n := range w.Nations() {
		capital, _ := w.Province(n.Capital)
		town, _ := w.Town(capital.Town)
		if _, err := w.AddUnit(n.ID, worldtest.UnitType, town.Hex); err != nil {
			return nil, err
		}
	}
	return kernel.NewLoop([]byte("sixteen byte seed"), w, systems...)
}

func step(w *world.World, u world.Unit, random *kernel.Stream) error {
	neighbours := u.Hex.Neighbours()
	i, err := random.Int64N(int64(len(neighbours)))
	if err != nil {
		return err
	}
	return w.MoveUnit(u.ID, neighbours[i])
}

func movement(run func(*world.World, kernel.Tick, *kernel.Stream) error) kernel.System[*world.World] {
	return kernel.System[*world.World]{Slot: kernel.SlotMovement, Cadence: kernel.Base, Run: run}
}

func wander(w *world.World, _ kernel.Tick, random *kernel.Stream) error {
	for u := range w.Units() {
		if err := step(w, u, random); err != nil {
			return err
		}
	}
	return nil
}

func TestTwoRunsAgree(t *testing.T) {
	t.Parallel()
	tick, err := kerneltest.FirstDifference(20_000, func() (*loop, error) { return newLoop(movement(wander)) })
	if err != nil || tick != -1 {
		t.Errorf("the runs differ at tick %d, error %v", tick, err)
	}
}

func TestMapOrderIsCaught(t *testing.T) {
	t.Parallel()
	careless := func(w *world.World, _ kernel.Tick, random *kernel.Stream) error {
		units := map[world.UnitID]world.Unit{}
		for u := range w.Units() {
			units[u.ID] = u
		}
		for _, u := range units { // The mistake: units draw their numbers in a random order.
			if err := step(w, u, random); err != nil {
				return err
			}
		}
		return nil
	}
	tick, err := kerneltest.FirstDifference(20_000, func() (*loop, error) { return newLoop(movement(careless)) })
	if err != nil || tick != 300 {
		t.Errorf("found at tick %d, error %v; want the first comparison, at 300", tick, err)
	}
}

func TestFirstDifferenceAtTheEnds(t *testing.T) {
	t.Parallel()
	calls := 0
	different := func(late bool) func() (*loop, error) {
		return func() (*loop, error) {
			calls++
			extra := calls%2 == 0
			l, err := newLoop(movement(func(w *world.World, tick kernel.Tick, _ *kernel.Stream) error {
				if extra && late && tick == 310 {
					return w.RemoveUnit(1)
				}
				return nil
			}))
			if extra && !late && err == nil {
				err = l.World().RemoveUnit(1)
			}
			return l, err
		}
	}
	if tick, err := kerneltest.FirstDifference(310, different(false)); tick != 0 || err != nil {
		t.Errorf("different worlds: tick %d, error %v", tick, err)
	}
	if tick, err := kerneltest.FirstDifference(310, different(true)); tick != 310 || err != nil {
		t.Errorf("different last ticks: tick %d, error %v", tick, err)
	}
}

type badState struct{}

func (badState) State(c *kernel.Coder) { c.Fail("never valid") }

func TestFirstDifferenceReportsErrors(t *testing.T) {
	t.Parallel()
	if _, err := kerneltest.FirstDifference(1, func() (*loop, error) { return nil, errBroken }); !errors.Is(err, errBroken) {
		t.Errorf("build: %v", err)
	}
	fail := movement(func(*world.World, kernel.Tick, *kernel.Stream) error { return errBroken })
	if _, err := kerneltest.FirstDifference(1, func() (*loop, error) { return newLoop(fail) }); !errors.Is(err, errBroken) {
		t.Errorf("step: %v", err)
	}
	bad := func() (*kernel.Loop[badState], error) {
		return kernel.NewLoop([]byte("sixteen byte seed"), badState{})
	}
	if _, err := kerneltest.FirstDifference(1, bad); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("hash: %v", err)
	}
}

type inner struct{ seen, Missed int8 }

type state struct {
	flag, NoFlag   bool
	text, NoText   string
	count, NoCount uint16
	rows, NoRows   []inner
	pair, NoPair   [3]int
	one, NoOne     *inner
	byKey, NoKey   map[string]inner
	full           map[string]inner
	Call           func()
	Queue          chan int
	Derived        int
}

func (s *state) encode() []byte {
	seen := []any{s.flag, s.text, s.count, s.pair[0], s.pair[2], len(s.rows), len(s.byKey), s.byKey[""].seen, s.full["key"].seen}
	for _, r := range s.rows {
		seen = append(seen, r.seen)
	}
	if s.one != nil {
		seen = append(seen, s.one.seen)
	}
	return fmt.Appendf(nil, "%q", seen)
}

func TestUnencodedFindsForgottenFields(t *testing.T) {
	t.Parallel()
	s := &state{rows: make([]inner, 5), full: map[string]inner{"key": {}}}
	want := []string{
		"state.NoFlag", "state.NoText", "state.NoCount",
		"state.rows[0].Missed", "state.rows[4].Missed",
		"state.NoRows", "state.NoRows[0].seen", "state.NoRows[0].Missed",
		"state.NoPair[0]", "state.NoPair[2]",
		"state.one.Missed", "state.NoOne", "state.NoOne.seen", "state.NoOne.Missed",
		"state.byKey[].Missed", "state.NoKey", "state.NoKey[].seen", "state.NoKey[].Missed",
		"state.full[key].Missed",
		"state.Call (func() cannot be state)", "state.Queue (chan int cannot be state)",
	}
	before := s.encode()
	if got := kerneltest.Unencoded(s, s.encode, "state.Derived"); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if !slices.Equal(before, s.encode()) || s.one != nil || s.byKey != nil || s.NoRows != nil {
		t.Error("the state was not put back")
	}
}

func TestUnencodedEncodesOncePerField(t *testing.T) {
	t.Parallel()
	calls := 0
	s := &struct {
		A, B int
		C    []int
	}{}
	encode := func() []byte {
		calls++
		return fmt.Appendf(nil, "%v", s)
	}
	if got := kerneltest.Unencoded(s, encode); len(got) > 0 {
		t.Errorf("got %q, want nothing", got)
	}
	// A, B, C with an element, that element, and the whole before and after.
	if calls != 6 {
		t.Errorf("encoded %d times, want 6", calls)
	}
}

func TestUnencodedNoticesALastingChange(t *testing.T) {
	t.Parallel()
	s := &state{}
	calls := 0
	encode := func() []byte {
		calls++
		return fmt.Append(nil, calls)
	}
	got := kerneltest.Unencoded(s, encode, "state.Call", "state.Queue")
	if want := []string{"state (was not put back)"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
