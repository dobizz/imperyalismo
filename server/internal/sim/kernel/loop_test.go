package kernel

import (
	"errors"
	"slices"
	"testing"
)

// trace is a world that only records what happened to it.
type trace struct{ runs []run }

type run struct {
	tick   Tick
	system string
}

// recorder returns a system that adds its name to the trace.
func recorder(slot Slot, cadence Cadence) System[*trace] {
	s := System[*trace]{Slot: slot, Cadence: cadence}
	s.Run = func(world *trace, tick Tick, _ *Stream) error {
		world.runs = append(world.runs, run{tick, s.name()})
		return nil
	}
	return s
}

func mustLoop[W any](t *testing.T, world W, systems ...System[W]) *Loop[W] {
	t.Helper()
	loop, err := NewLoop(testSeed(), world, systems...)
	if err != nil {
		t.Fatal(err)
	}
	return loop
}

func step[W any](t *testing.T, loop *Loop[W], ticks int) {
	t.Helper()
	for range ticks {
		if err := loop.Step(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTraceOfOneHour(t *testing.T) {
	// The order from docs/design/architecture.md, written out again so that a change is noticed.
	order := []string{
		"commands", "orders", "movement", "combat", "economy", "diplomacy", "tech", "events", "victory", "vision",
	}
	// One system per slot and cadence, registered backwards.
	var systems []System[*trace]
	for slot := SlotVision; slot >= SlotCommands; slot-- {
		for _, cadence := range []Cadence{Governance, Economy, Base} {
			systems = append(systems, recorder(slot, cadence))
		}
	}
	world := &trace{}
	loop := mustLoop(t, world, systems...)
	if loop.Tick() != 0 || len(world.runs) != 0 {
		t.Fatalf("a new loop is at tick %d with %d runs, want nothing to have run", loop.Tick(), len(world.runs))
	}
	step(t, loop, 18_000)
	if loop.Tick() != 18_000 {
		t.Errorf("tick = %d, want 18000", loop.Tick())
	}

	counts := map[string]int{}
	next := 0
	for tick := Tick(1); tick <= 18_000; tick++ {
		for _, slot := range order {
			for _, c := range []struct {
				name string
				due  bool
			}{{"/base", true}, {"/economy", tick%300 == 0}, {"/governance", tick == 18_000}} {
				if !c.due {
					continue
				}
				want := run{tick, slot + c.name}
				if next == len(world.runs) || world.runs[next] != want {
					t.Fatalf("run %d is not %v", next, want)
				}
				counts[want.system]++
				next++
			}
		}
	}
	if next != len(world.runs) {
		t.Errorf("%d runs, want %d", len(world.runs), next)
	}
	for _, slot := range order {
		if b, e, g := counts[slot+"/base"], counts[slot+"/economy"], counts[slot+"/governance"]; b != 18_000 || e != 60 || g != 1 {
			t.Errorf("%s ran %d, %d and %d times, want 18000, 60 and 1", slot, b, e, g)
		}
	}
}

func TestNewLoopReportsEveryProblem(t *testing.T) {
	ok := recorder(SlotCombat, Base)
	noRun := System[*trace]{Slot: SlotTech, Cadence: Base}
	tests := []struct {
		name    string
		systems []System[*trace]
		want    string // Every problem on its own line.
		errs    []error
	}{
		{"slot too high", []System[*trace]{recorder(slotCount, Base)}, "system Slot(10)/base: unknown slot", []error{ErrUnknownSlot}},
		{"slot too low", []System[*trace]{recorder(-1, Base)}, "system Slot(-1)/base: unknown slot", []error{ErrUnknownSlot}},
		{"cadence", []System[*trace]{recorder(SlotTech, 0)}, "system tech/Cadence(0): unknown cadence", []error{ErrUnknownCadence}},
		{"duplicate", []System[*trace]{ok, recorder(SlotTech, Base), ok}, "system combat/base: duplicate system", []error{ErrDuplicateSystem}},
		{"no function", []System[*trace]{noRun}, "system tech/base: system has no run function", []error{ErrNoRun}},
		{
			"several",
			[]System[*trace]{noRun, ok, recorder(SlotVision, 7), ok},
			"system combat/base: duplicate system\nsystem tech/base: system has no run function\nsystem vision/Cadence(7): unknown cadence",
			[]error{ErrDuplicateSystem, ErrNoRun, ErrUnknownCadence},
		},
	}
	for _, tt := range tests {
		loop, err := NewLoop(testSeed(), &trace{}, tt.systems...)
		if loop != nil || err == nil || err.Error() != tt.want {
			t.Errorf("%s: error = %v, want %s", tt.name, err, tt.want)
		}
		for _, want := range tt.errs {
			if !errors.Is(err, want) {
				t.Errorf("%s: the error does not wrap %v", tt.name, want)
			}
		}
	}
	if _, err := NewLoop([]byte("short"), &trace{}, ok); !errors.Is(err, ErrSeedTooShort) {
		t.Errorf("short seed: %v", err)
	}
}

// starter is a memory that draws one number at the start of a match.
type starter struct {
	number int64
	err    error
}

func (s *starter) Start(random *Stream) error {
	if s.err == nil {
		s.number, s.err = random.Int64N(1 << 62)
	}
	return s.err
}

func (s *starter) State(c *Coder) { CodeInt(c, &s.number) }

func TestMemoryStartsWithItsStream(t *testing.T) {
	system := System[*register]{Slot: SlotVision, Cadence: Base, Run: func(*register, Tick, *Stream) error { return nil }}
	memory := &starter{}
	system.Memory = memory
	loop := mustLoop(t, &register{}, system)
	random, err := NewStream(testSeed(), "vision/base")
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := random.Int64N(1 << 62); memory.number != want {
		t.Errorf("the memory drew %d, want %d", memory.number, want)
	}

	data, err := EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	restored := &starter{err: errors.New("started again")}
	system.Memory = restored
	if _, err := DecodeState(data, &register{}, system); err != nil || restored.number != memory.number {
		t.Errorf("restored the number %d, want %d; error %v", restored.number, memory.number, err)
	}

	system.Memory = &starter{err: ErrBound}
	if loop, err := NewLoop(testSeed(), &register{}, system); loop != nil || !errors.Is(err, ErrBound) {
		t.Errorf("a memory that cannot start gives %v", err)
	}
}

func TestNewLoopKeepsItsArguments(t *testing.T) {
	systems := []System[*trace]{recorder(SlotVision, Base), recorder(SlotCommands, Base)}
	world := &trace{}
	loop := mustLoop(t, world, systems...)
	if systems[0].Slot != SlotVision {
		t.Error("NewLoop reordered the caller's slice")
	}
	systems[0], systems[1] = System[*trace]{}, System[*trace]{}
	step(t, loop, 1)
	if len(world.runs) != 2 {
		t.Errorf("runs = %v, want both systems", world.runs)
	}
}

func TestSystemErrorStopsTheLoop(t *testing.T) {
	errBroken := errors.New("ledger does not balance")
	world := &trace{}
	broken := System[*trace]{Slot: SlotEconomy, Cadence: Economy, Run: func(*trace, Tick, *Stream) error {
		return errBroken
	}}
	loop := mustLoop(t, world, recorder(SlotCombat, Base), broken, recorder(SlotVision, Base))
	step(t, loop, 299)

	for range 2 { // The second call must neither carry on nor run anything.
		err := loop.Step()
		if !errors.Is(err, errBroken) || err.Error() != "tick 300: system economy/economy: ledger does not balance" {
			t.Fatalf("error = %v", err)
		}
		if loop.Tick() != 299 {
			t.Errorf("tick = %d, want 299, the last complete one", loop.Tick())
		}
		if last := world.runs[len(world.runs)-1]; last != (run{300, "combat/base"}) || len(world.runs) != 2*299+1 {
			t.Errorf("%d runs, the last is %v; want the tick to end at the failure", len(world.runs), last)
		}
	}
}

// draws is a world that holds the numbers that each system drew.
type draws map[string][]int64

func drawer(slot Slot, cadence Cadence, count int) System[draws] {
	s := System[draws]{Slot: slot, Cadence: cadence}
	s.Run = func(world draws, _ Tick, random *Stream) error {
		for range count {
			v, err := random.Int64N(1 << 40)
			if err != nil {
				return err
			}
			world[s.name()] = append(world[s.name()], v)
		}
		return nil
	}
	return s
}

func TestSystemsHaveTheirOwnStreams(t *testing.T) {
	alone, together := draws{}, draws{}
	step(t, mustLoop(t, alone, drawer(SlotCombat, Base, 1)), 600)
	step(t, mustLoop(t, together,
		drawer(SlotCommands, Base, 3), drawer(SlotCombat, Base, 1), drawer(SlotCombat, Economy, 1)), 600)

	if !slices.Equal(alone["combat/base"], together["combat/base"]) {
		t.Error("another system changed the numbers that combat drew")
	}
	if a, b := together["combat/base"], together["combat/economy"]; len(b) != 2 || slices.Equal(a[:2], b) {
		t.Errorf("two cadences of one slot share a stream: %v and %v", a[:2], b)
	}
	// The name of the stream is part of the save format and of every replay.
	want := mustStream(t, testSeed(), "combat/base")
	for i, got := range alone["combat/base"] {
		if v := draw(t, want, 1<<40); v != got {
			t.Fatalf("draw %d = %d, want %d", i, got, v)
		}
	}
}

// A system that draws no random numbers leaves the state as it is without it.
func TestSystemWithoutRandomness(t *testing.T) {
	t.Parallel()
	quiet := System[*register]{Slot: SlotMovement, Cadence: Base, NoRandom: true, Run: func(_ *register, _ Tick, random *Stream) error {
		if random != nil {
			return errors.New("a system without randomness got a stream")
		}
		return nil
	}}
	encode := func(systems ...System[*register]) []byte {
		loop, err := NewLoop(testSeed(), &register{}, systems...)
		if err != nil {
			t.Fatal(err)
		}
		step(t, loop, 3)
		data, err := EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	without := encode()
	if with := encode(quiet); !slices.Equal(with, without) {
		t.Errorf("the state changes: %x and %x", with, without)
	}
	if _, err := DecodeState(without, &register{}, quiet); err != nil {
		t.Errorf("DecodeState() = %v", err)
	}
	quiet.Memory = &register{}
	if _, err := NewLoop(testSeed(), &register{}, quiet); !errors.Is(err, ErrMemoryWithoutRandom) {
		t.Errorf("NewLoop() = %v, want ErrMemoryWithoutRandom", err)
	}
}
