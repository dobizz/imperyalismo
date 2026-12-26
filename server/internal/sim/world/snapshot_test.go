package world_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

type (
	matchLoop  = kernel.Loop[*world.World]
	matchQueue = kernel.Queue[*world.World, world.UnitID]
)

// matchSystems returns rules that use every part of the state: units wander at random, and a command
// copies one of the seat's units. Seat n plays nation n.
func matchSystems(t testing.TB) (*matchQueue, []kernel.System[*world.World]) {
	t.Helper()
	queue, err := kernel.NewQueue(kernel.Rules[*world.World, world.UnitID]{
		Decode: func(payload []byte) (world.UnitID, error) {
			if len(payload) != 4 {
				return 0, errors.New("want 4 bytes")
			}
			return world.UnitID(binary.BigEndian.Uint32(payload)), nil
		},
		Owns: func(w *world.World, seat kernel.Seat, id world.UnitID) bool {
			unit, ok := w.Unit(id)
			return ok && unit.Owner == world.NationID(seat)
		},
		Apply: func(w *world.World, _ kernel.Tick, _ *kernel.Stream, _ kernel.Seat, id world.UnitID) (kernel.Result, error) {
			unit, _ := w.Unit(id)
			_, err := w.AddUnit(unit.Owner, unit.Type, unit.Hex)
			return kernel.Accepted, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wander := kernel.System[*world.World]{
		Slot: kernel.SlotMovement, Cadence: kernel.Base,
		Run: func(w *world.World, _ kernel.Tick, random *kernel.Stream) error {
			for u := range w.Units() {
				neighbours := u.Hex.Neighbours()
				i, err := random.Int64N(int64(len(neighbours)))
				if err != nil {
					return err
				}
				if err := w.MoveUnit(u.ID, neighbours[i]); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return queue, []kernel.System[*world.World]{queue.System(), wander}
}

// newMatch returns a match with two units of nation 1 and one of nation 2, and one removed.
func newMatch(t testing.TB) (*matchQueue, *matchLoop) {
	t.Helper()
	w := worldtest.New()
	for _, owner := range []world.NationID{1, 1, 2, 2} {
		if _, err := w.AddUnit(owner, worldtest.UnitType, at(0, 100)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.RemoveUnit(4); err != nil { // Its ID must stay used after a restart.
		t.Fatal(err)
	}
	queue, systems := matchSystems(t)
	return queue, newLoop(t, w, systems...)
}

func run(t testing.TB, loop *matchLoop, ticks int) {
	t.Helper()
	for range ticks {
		if err := loop.Step(); err != nil {
			t.Fatal(err)
		}
	}
}

func save(t testing.TB, loop *matchLoop) []byte {
	t.Helper()
	data, err := world.EncodeSnapshot(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func load(t testing.TB, data []byte) (*matchQueue, *matchLoop) {
	t.Helper()
	queue, systems := matchSystems(t)
	loop, err := world.DecodeSnapshot(data, world.Blank(worldtest.Content()), systems...)
	if err != nil {
		t.Fatal(err)
	}
	return queue, loop
}

func TestLoadedMatchCarriesOn(t *testing.T) {
	t.Parallel()
	order := func(queue *matchQueue, id byte, unit uint32) kernel.Receipt {
		receipt, err := queue.Submit(1, kernel.CommandID{id}, binary.BigEndian.AppendUint32(nil, unit))
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	queue, straight := newMatch(t)
	order(queue, 1, 3) // A foreign unit.
	run(t, straight, 100)
	order(queue, 2, 1) // This still waits when the match is saved.

	data := save(t, straight)
	loadedQueue, loaded := load(t, data)
	if loaded.Tick() != 100 || hash(t, loaded) != hash(t, straight) || !bytes.Equal(save(t, loaded), data) {
		t.Fatal("the loaded match differs from the saved one")
	}
	for name, l := range map[string]*matchLoop{"straight": straight, "loaded": loaded} {
		run(t, l, 5_000)
		if u, ok := l.World().Unit(5); !ok || u.Owner != 1 {
			t.Errorf("%s: the waiting command did not run, or reused an ID: %+v", name, u)
		}
	}
	if a, b := hash(t, straight), hash(t, loaded); a != b {
		t.Errorf("after 5,000 ticks the hash is %v, want %v", b, a)
	}
	if got := order(loadedQueue, 1, 1); got.Result != kernel.InvalidTarget {
		t.Errorf("a repeated command got %+v, want its first result", got)
	}
}

func TestDecodeSnapshotRefusesDamage(t *testing.T) {
	t.Parallel()
	_, loop := newMatch(t)
	run(t, loop, 3)
	good := save(t, loop)
	try := func(data []byte) error {
		_, systems := matchSystems(t)
		_, err := world.DecodeSnapshot(data, world.Blank(worldtest.Content()), systems...)
		return err
	}
	for i := 0; i < len(good); i += 1 + i/40 {
		bad := bytes.Clone(good)
		bad[i] ^= 0x10
		// The version itself can turn into an older one, for which the state then does not fit.
		older := i == 5 && bad[i] > 0 && bad[i] < world.SnapshotVersion
		if err := try(bad); !errors.Is(err, world.ErrSnapshot) && !errors.Is(err, world.ErrSnapshotVersion) &&
			(!older || !errors.Is(err, kernel.ErrEncoding)) {
			t.Errorf("byte %d changed: error = %v", i, err)
		}
		if err := try(good[:i]); !errors.Is(err, world.ErrSnapshot) {
			t.Errorf("cut to %d bytes: error = %v", i, err)
		}
	}
	if err := try(append(bytes.Clone(good), 0)); !errors.Is(err, world.ErrSnapshot) {
		t.Errorf("a byte too many: %v", err)
	}
	for _, version := range []byte{0, world.SnapshotVersion + 1} {
		other := bytes.Clone(good)
		other[5] = version
		if err := try(other); !errors.Is(err, world.ErrSnapshotVersion) {
			t.Errorf("version %d: %v", version, err)
		}
	}
}

func TestDecodeSnapshotChecksTheWorld(t *testing.T) {
	t.Parallel()
	for name, damage := range world.Damage {
		_, loop := newMatch(t)
		damage(loop.World())
		_, systems := matchSystems(t)
		if _, err := world.DecodeSnapshot(save(t, loop), world.Blank(worldtest.Content()), systems...); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	other := *worldtest.Content()
	other.Hash[0]++
	_, loop := newMatch(t)
	_, systems := matchSystems(t)
	if _, err := world.DecodeSnapshot(save(t, loop), world.Blank(&other), systems...); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("other content: %v", err)
	}
}

func TestSnapshotSizeIsLimited(t *testing.T) {
	t.Parallel()
	state := make([]byte, 1000) // This packs into a few bytes.
	if _, err := world.PackState(state, 999); !errors.Is(err, world.ErrSnapshot) {
		t.Errorf("pack: %v", err)
	}
	data, err := world.PackState(state, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := world.UnpackState(data, 999); !errors.Is(err, world.ErrSnapshot) {
		t.Errorf("unpack: %v", err)
	}
	if version, got, err := world.UnpackState(data, 1000); err != nil || version != world.SnapshotVersion || !bytes.Equal(got, state) {
		t.Errorf("unpack at the limit: %v", err)
	}
}

func TestNoSnapshotAfterAFailure(t *testing.T) {
	t.Parallel()
	errBroken := errors.New("broken")
	loop := newLoop(t, worldtest.New(), kernel.System[*world.World]{
		Slot: kernel.SlotTech, Cadence: kernel.Base,
		Run: func(*world.World, kernel.Tick, *kernel.Stream) error { return errBroken },
	})
	if err := loop.Step(); !errors.Is(err, errBroken) {
		t.Fatal(err)
	}
	if _, err := world.EncodeSnapshot(loop); !errors.Is(err, errBroken) {
		t.Errorf("error = %v", err)
	}
}

// The input is a patch, because a whole state is too large to fuzz quickly. It goes into a valid
// snapshot, or into the state inside one, which then gets a valid checksum. Neither may panic, and
// state that is accepted must be written back unchanged.
func FuzzDecodeSnapshot(f *testing.F) {
	queue, loop := newMatch(f)
	run(f, loop, 3)
	if _, err := queue.Submit(1, kernel.CommandID{1}, []byte("wait")); err != nil {
		f.Fatal(err)
	}
	snapshot := save(f, loop)
	_, state, err := world.UnpackState(snapshot, 1<<20)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(true, true, uint32(0), []byte{})
	f.Add(true, false, uint32(40), []byte{0xff, 0xff, 0xff, 0xff, 0x0f})
	f.Add(true, false, uint32(3000), []byte{0})
	f.Add(false, false, uint32(100), []byte{1})
	f.Add(false, true, uint32(len(snapshot)), []byte("IMPY\x00\x01")) //nolint:gosec // Small.
	// The offset counts from the end, where the entities are. Cut drops what follows the patch.
	f.Fuzz(func(t *testing.T, inState, cut bool, offset uint32, patch []byte) {
		data := snapshot
		if inState {
			data = state
		}
		start := len(data) - int(offset)%(len(data)+1)
		patched := append(bytes.Clone(data[:start]), patch...)
		if !cut && len(patched) < len(data) {
			patched = append(patched, data[len(patched):]...)
		}
		if inState {
			var err error
			if patched, err = world.PackState(patched, 1<<20); err != nil {
				t.Skip()
			}
		}
		_, systems := matchSystems(t)
		loop, err := world.DecodeSnapshot(patched, world.Blank(worldtest.Content()), systems...)
		if err != nil {
			return
		}
		_, want, err := world.UnpackState(patched, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := kernel.EncodeState(loop); err != nil || !bytes.Equal(got, want) {
			t.Errorf("the state changed when it was loaded and saved: %v", err)
		}
		_ = loop.Step() // It may fail, but not panic.
	})
}

func BenchmarkSnapshot(b *testing.B) {
	_, loop := newMatch(b)
	data := save(b, loop)
	b.Logf("%d bytes", len(data))
	b.Run("encode", func(b *testing.B) {
		for b.Loop() {
			save(b, loop)
		}
	})
	b.Run("decode", func(b *testing.B) {
		for b.Loop() {
			load(b, data)
		}
	})
}
