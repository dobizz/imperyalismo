package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	unitsPerNation = 200
	// journey is how many hexes away a unit goes at most before it plans the next way.
	journey = 12
	target  = 20 * time.Millisecond
)

var errTicks = errors.New("at least one tick is needed")

// scenario is a way to keep 3,200 units busy.
type scenario struct {
	name string
	// pace is the ticks that a unit needs for a hex.
	pace func(content.Unit) int
}

var scenarios = []scenario{
	{"every unit marches at its speed", func(u content.Unit) int {
		return max(1, int(int64(kernel.Economy)*1000/max(1, u.Speed)))
	}},
	{"every unit enters a hex each second", func(content.Unit) int { return 5 }},
}

func run(contentDir string, ticks, snapshotEvery int, out io.Writer) error {
	if ticks < 1 {
		return errTicks
	}
	root, err := os.OpenRoot(contentDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	set, err := content.Load(root.FS())
	if err != nil {
		return err
	}
	for _, s := range scenarios {
		m, err := newCrowd(set, s)
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		r, err := measure(m, ticks, snapshotEvery)
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		if _, err := fmt.Fprintf(out, "%s: %d nations, %d units, %d ticks\n%s", s.name, kernel.MaxSeats, len(m.walkers), ticks, r); err != nil {
			return err
		}
	}
	return nil
}

// crowd is a match whose units never rest. The rules have no movement yet, so the crowd stands in for
// it: it plans ways with the real pathfinder and moves the units before each step.
type crowd struct {
	*state.Match
	finder  world.Pathfinder
	random  *kernel.Stream
	walkers []walker
	plans   int
}

type walker struct {
	unit world.UnitID
	pace int
	way  []world.Hex // What is left of it.
}

func newCrowd(set *content.Set, s scenario) (*crowd, error) {
	seed := []byte("the seed of the load benchmark")
	seats := map[kernel.Seat]string{}
	for key := range set.Nations.All() {
		if len(seats) < kernel.MaxSeats {
			seats[kernel.Seat(len(seats)+1)] = key //nolint:gosec // At most 16.
		}
	}
	m, err := state.New(state.Config{Content: set, Seed: seed, Seats: seats})
	if err != nil {
		return nil, err
	}
	random, err := kernel.NewStream(seed, "loadbench")
	if err != nil {
		return nil, err
	}
	c := &crowd{Match: m, random: random}
	var kinds []content.Unit
	for _, u := range set.Units.All() {
		if u.Class != "" && u.Class != content.ClassNavy && u.Class != content.ClassTransport {
			kinds = append(kinds, u)
		}
	}
	w := m.State().World
	land := map[world.NationID][]world.Hex{}
	for row := range world.Height {
		for col := range world.Width {
			h, err := world.HexAt(col, row)
			if err != nil {
				return nil, err
			}
			if p, ok := w.Province(w.Tile(h).Province); ok && p.Owner != 0 {
				land[p.Owner] = append(land[p.Owner], h)
			}
		}
	}
	for n := range w.Nations() {
		for i := range unitsPerNation {
			kind := kinds[i%len(kinds)]
			at, err := c.draw(len(land[n.ID]))
			if err != nil {
				return nil, err
			}
			id, err := w.AddUnit(n.ID, kind.Key, land[n.ID][at])
			if err != nil {
				return nil, err
			}
			c.walkers = append(c.walkers, walker{unit: id, pace: s.pace(kind)})
		}
	}
	return c, nil
}

func (c *crowd) draw(n int) (int, error) {
	i, err := c.random.Int64N(int64(n))
	return int(i), err
}

// costs keeps units on land. The numbers only have to differ, so that the pathfinder has to choose.
var costs = world.Costs{
	world.Plains: 2, world.Farmland: 2, world.Forest: 3, world.Jungle: 5, world.Hills: 4, world.Mountains: 6,
	world.Desert: 3, world.Tundra: 3, world.Swamp: 5,
}

// move moves every unit whose turn it is.
func (c *crowd) move() error {
	w := c.State().World
	for i := range c.walkers {
		walker := &c.walkers[i]
		if (int(c.Tick())+i)%walker.pace != 0 {
			continue
		}
		u, _ := w.Unit(walker.unit)
		if len(walker.way) == 0 {
			way, err := c.plan(u.Hex)
			if err != nil {
				return err
			}
			walker.way = way
		}
		if len(walker.way) == 0 {
			continue // No way there. Another goal is drawn next time.
		}
		if err := w.MoveUnit(walker.unit, walker.way[0]); err != nil {
			return err
		}
		walker.way = walker.way[1:]
	}
	return nil
}

// plan returns the way to a place nearby, or nothing if there is none.
func (c *crowd) plan(from world.Hex) ([]world.Hex, error) {
	east, err := c.draw(2*journey + 1)
	if err != nil {
		return nil, err
	}
	south, err := c.draw(2*journey + 1)
	if err != nil {
		return nil, err
	}
	to, err := world.HexAt(from.Col()+east-journey, from.Row()+south-journey)
	if err != nil {
		return nil, nil //nolint:nilerr // North or south of the map is no place to go.
	}
	c.plans++
	w := c.State().World
	path, err := c.finder.Find(from, to, func(h world.Hex) (world.Terrain, bool) {
		return w.Tile(h).Terrain, from.Distance(h) <= 3*journey
	}, &costs)
	if errors.Is(err, world.ErrNoPath) {
		return nil, nil
	}
	return path.Hexes[1:], err
}

// result holds how long things took.
type result struct {
	ticks, copies []time.Duration
	plans         int
}

// measure runs ticks as a match does. The copy for a snapshot is a part of the tick that it follows,
// because it holds up the match in the same way.
func measure(c *crowd, ticks, snapshotEvery int) (result, error) {
	r := result{ticks: make([]time.Duration, 0, ticks)}
	for range ticks {
		start := time.Now()
		if err := errors.Join(c.move(), c.Step()); err != nil {
			return r, err
		}
		if int(c.Tick())%snapshotEvery == 0 {
			copying := time.Now()
			_, hashErr := c.Hash()
			_, captureErr := c.Capture()
			if err := errors.Join(hashErr, captureErr); err != nil {
				return r, err
			}
			r.copies = append(r.copies, time.Since(copying))
		}
		r.ticks = append(r.ticks, time.Since(start))
	}
	r.plans = c.plans
	return r, nil
}

func (r result) String() string {
	line := func(name string, d time.Duration) string {
		return fmt.Sprintf("  %-20s %8.3f ms\n", name, float64(d.Microseconds())/1000)
	}
	slices.Sort(r.ticks)
	p99 := percentile(r.ticks, 99)
	verdict := "met"
	if p99 >= target {
		verdict = "MISSED"
	}
	text := line("tick p50", percentile(r.ticks, 50)) + line("tick p99", p99) + line("tick max", r.ticks[len(r.ticks)-1])
	if len(r.copies) > 0 {
		text += line("copy for a snapshot", slices.Max(r.copies))
	}
	return text + fmt.Sprintf("  %-20s %8d\n  target: p99 under %v, %s\n", "paths planned", r.plans, target, verdict)
}

// percentile returns the smallest value that p percent of the sorted values do not exceed.
func percentile(sorted []time.Duration, p int) time.Duration {
	return sorted[max(0, (len(sorted)*p+99)/100-1)]
}
