package vision

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// crowd returns a world with 16 nations and 3,200 units spread over the map, and all its units.
func crowd(tb testing.TB) (*world.World, []world.UnitID) {
	random := rand.New(rand.NewPCG(3200, 16)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	var ids []world.UnitID
	for i := range 3200 {
		h := at(random.IntN(world.Width), random.IntN(world.Height))
		ids = append(ids, addUnit(tb, w, world.NationID(i%16+1), h)) //nolint:gosec // At most 16.
	}
	return w, ids
}

// step moves every n-th unit to a neighbouring hex.
func step(tb testing.TB, w *world.World, ids []world.UnitID, tick, n int) {
	for i := tick % n; i < len(ids); i += n {
		u, _ := w.Unit(ids[i])
		next := u.Hex.Neighbours()
		moveUnit(tb, w, u.ID, next[(tick/n+i)%len(next)])
	}
}

// The whole tick must stay under 20 ms at p99, so vision may take only a small part of that.
func BenchmarkUpdate(b *testing.B) {
	for _, bm := range []struct {
		name         string
		every, sight int
	}{
		{"every unit moves, range 3", 1, 3},
		{"every unit moves, range 6", 1, 6},
		{"one in ten moves, range 3", 10, 3},
	} {
		b.Run(bm.name, func(b *testing.B) {
			w, ids := crowd(b)
			v := start(w, ranges(bm.sight))
			var times []time.Duration
			b.ReportAllocs()
			for tick := 1; b.Loop(); tick++ {
				b.StopTimer()
				step(b, w, ids, tick, bm.every)
				b.StartTimer()
				start := time.Now() //nolint:forbidigo // Measures the simulation from outside.
				v.Update(kernel.Tick(tick))
				times = append(times, time.Since(start)) //nolint:forbidigo // As above.
			}
			slices.Sort(times)
			p99 := times[len(times)*99/100].Microseconds()
			b.ReportMetric(float64(p99), "p99-µs") //nolint:forbidigo // What the function takes.
		})
	}
}

// BenchmarkDeltas builds the messages for one connection of each of the 16 nations after every tick.
func BenchmarkDeltas(b *testing.B) {
	for _, bm := range []struct {
		name         string
		every, sight int
	}{
		{"every unit moves, range 6", 1, 6},
		{"one in ten moves, range 3", 10, 3},
		{"one in fifty moves, range 3", 50, 3},
	} {
		b.Run(bm.name, func(b *testing.B) {
			w, ids := crowd(b)
			v := New(w, ranges(bm.sight), Secret{})
			var feeds []*Feed
			for n := range w.Nations() {
				feed := newFeed(b, v, n.ID)
				feed.Next()
				feeds = append(feeds, feed)
			}
			var times []time.Duration
			size, snapshots := 0, 0
			b.ReportAllocs()
			for tick := 1; b.Loop(); tick++ {
				b.StopTimer()
				step(b, w, ids, tick, bm.every)
				v.Update(kernel.Tick(tick))
				b.StartTimer()
				start := time.Now() //nolint:forbidigo // Measures the simulation from outside.
				for _, feed := range feeds {
					message := feed.Next()
					size += proto.Size(message)
					if message.GetViewSnapshot() != nil {
						snapshots++
					}
				}
				times = append(times, time.Since(start)) //nolint:forbidigo // As above.
			}
			slices.Sort(times)
			//nolint:forbidigo // What the function takes.
			for unit, value := range map[string]float64{
				"p99-µs":           float64(times[len(times)*99/100].Microseconds()),
				"bytes/message":    float64(size / len(times) / len(feeds)),
				"snapshots/update": float64(snapshots) / float64(len(times)),
			} {
				b.ReportMetric(value, unit)
			}
		})
	}
}

// BenchmarkSnapshot builds the views of all 16 nations, which have explored much of the map. This
// happens when a player connects and not in every tick.
func BenchmarkSnapshot(b *testing.B) {
	v := explorers(b)
	b.ReportAllocs()
	for b.Loop() {
		for n := range v.world.Nations() {
			snapshot(b, v, n.ID)
		}
	}
}

func BenchmarkAppendMemory(b *testing.B) {
	v := explorers(b)
	data := v.AppendMemory(nil)
	b.ReportAllocs()
	for b.Loop() {
		data = v.AppendMemory(data[:0])
	}
	b.ReportMetric(float64(len(data)), "bytes") //nolint:forbidigo // What the function takes.
}

func BenchmarkKnown(b *testing.B) {
	v := explorers(b)
	for b.Loop() {
		v.Known(1, func(world.NationID) bool { return true })
	}
}

// explorers returns the vision of a crowd that has moved about for a while.
func explorers(tb testing.TB) *Vision {
	w, ids := crowd(tb)
	v := start(w, ranges(3))
	for tick := 1; tick <= 100; tick++ {
		step(tb, w, ids, tick, 1)
		v.Update(kernel.Tick(tick))
	}
	return v
}
