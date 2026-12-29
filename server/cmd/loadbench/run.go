package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	unitsPerNation = 200
	// journey is how many hexes away a unit goes at most before it plans the next way.
	journey = 12
	// battleRadius is how far from the middle of a battle its units start, in hexes.
	battleRadius = 10
	target       = 20 * time.Millisecond
)

var errTicks = errors.New("at least one tick is needed")

// scenario is a way to keep 3,200 units busy.
type scenario struct {
	name string
	// pace is the ticks that a unit needs for a hex. It is for a scenario without orders, in which the
	// benchmark moves the units itself.
	pace func(content.Unit) int
	// orders gives the orders that a nation sends at a tick, if the units move by the rules.
	orders func(*crowd, *pb.ViewSnapshot) ([]*pb.MoveUnits, error)
	// every is the ticks between two orders of a nation, and stagger those between the orders of one
	// nation and the next.
	every, stagger int
	// battle puts all units in one place, with every nation at war with every other. Their losses are made
	// good, so that the battle is as large at the end as at the start.
	battle bool
}

var scenarios = []scenario{
	{name: "every unit at rest is sent nearby", orders: (*crowd).nearby, every: 100, stagger: 6},
	{name: "every nation sends all its units far away", orders: (*crowd).faraway, every: 600},
	{name: "every nation fights every other in one place", orders: (*crowd).nearby, every: 100, stagger: 6, battle: true},
	{name: "every unit enters a hex each second", pace: func(content.Unit) int { return 5 }},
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

// crowd is a match whose units are kept busy, with orders as players send them. One scenario moves far
// more units than the rules would: there the crowd moves them itself before each step.
type crowd struct {
	*state.Match
	scenario scenario
	sent     uint64 // Orders, for their IDs.
	finder   world.Pathfinder
	random   *kernel.Stream
	walkers  []walker
	plans    int
	fallen   int // Units that were replaced.
}

type walker struct {
	unit world.UnitID
	// owner, kind and start are for a new unit in its place.
	owner world.NationID
	kind  string
	start world.Hex
	pace  int
	way   []world.Hex // What is left of it.
}

func newCrowd(set *content.Set, s scenario) (*crowd, error) {
	seed := []byte("the seed of the load benchmark")
	seats := map[kernel.Seat]string{}
	for key := range set.Playable() {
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
	c := &crowd{Match: m, scenario: s, random: random}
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
	if s.battle {
		if land, err = battlefield(m.State(), land); err != nil {
			return nil, err
		}
	}
	for n := range w.Players() {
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
			pace := 0
			if s.pace != nil {
				pace = s.pace(kind)
			}
			c.walkers = append(c.walkers, walker{unit: id, owner: n.ID, kind: kind.Key, start: land[n.ID][at], pace: pace})
		}
	}
	return c, nil
}

// battlefield declares war between all nations, and gives each of them the same land: what is near the first
// capital.
func battlefield(s *state.State, land map[world.NationID][]world.Hex) (map[world.NationID][]world.Hex, error) {
	var nations []world.NationID
	var middle world.Hex
	for n := range s.World.Players() {
		if len(nations) == 0 {
			capital, _ := s.World.Province(n.Capital)
			town, _ := s.World.Town(capital.Town)
			middle = town.Hex
		}
		for _, other := range nations {
			if err := s.Wars.Declare(0, n.ID, other, true); err != nil {
				return nil, err
			}
		}
		nations = append(nations, n.ID)
	}
	var near []world.Hex
	for _, n := range nations {
		for _, h := range land[n] {
			if h.Distance(middle) <= battleRadius {
				near = append(near, h)
			}
		}
	}
	field := map[world.NationID][]world.Hex{}
	for _, n := range nations {
		field[n] = near
	}
	return field, nil
}

// heal makes good what the units lost in a battle. A new one takes the place of each that fell.
func (c *crowd) heal() error {
	if !c.scenario.battle {
		return nil
	}
	w := c.State().World
	for i := range c.walkers {
		walker := &c.walkers[i]
		u, ok := w.Unit(walker.unit)
		if !ok {
			id, err := w.AddUnit(walker.owner, walker.kind, walker.start)
			if err != nil {
				return err
			}
			walker.unit = id
			c.fallen++
			continue
		}
		if u.Strength == u.FullStrength && u.Morale == world.FullMorale {
			continue
		}
		if err := errors.Join(w.SetStrength(u.ID, u.FullStrength), w.SetMorale(u.ID, world.FullMorale)); err != nil {
			return err
		}
	}
	return nil
}

func (c *crowd) draw(n int) (int, error) {
	i, err := c.random.Int64N(int64(n))
	return int(i), err
}

// order submits the orders of the nations whose turn it is. The first turn comes after the first tick,
// because nobody has a unit in view before it.
func (c *crowd) order() error {
	for i := range kernel.MaxSeats {
		if (int(c.Tick())+i*c.scenario.stagger)%c.scenario.every != 1 {
			continue
		}
		seat := kernel.Seat(i + 1) //nolint:gosec // At most 16.
		view, ok := c.View(seat)
		if !ok {
			return fmt.Errorf("seat %d has no nation", seat)
		}
		orders, err := c.scenario.orders(c, view)
		if err != nil {
			return err
		}
		for _, o := range orders {
			payload, err := proto.Marshal(&pb.Command{Intention: &pb.Command_MoveUnits{MoveUnits: o}})
			if err != nil {
				return err
			}
			c.sent++
			var id kernel.CommandID
			binary.BigEndian.PutUint64(id[:], c.sent)
			receipt, err := c.Submit(seat, id, payload)
			if err != nil {
				return err
			}
			if receipt.Result != kernel.Waiting {
				return fmt.Errorf("an order was refused with result %d", receipt.Result)
			}
		}
	}
	return nil
}

// nearby sends the units that have no way to go to places near them, as many as can wait at a time.
func (c *crowd) nearby(view *pb.ViewSnapshot) ([]*pb.MoveUnits, error) {
	var orders []*pb.MoveUnits
	for _, u := range view.Units {
		if u.Owner != view.Nation || u.Route != nil || len(orders) == kernel.MaxWaiting {
			continue
		}
		column, err := c.draw(2*journey + 1)
		if err != nil {
			return nil, err
		}
		row, err := c.draw(2*journey + 1)
		if err != nil {
			return nil, err
		}
		orders = append(orders, &pb.MoveUnits{
			Units:  []uint64{u.Id},
			Column: uint32((int(u.Column) + column - journey + world.Width) % world.Width), //nolint:gosec // On the map.
			Row:    uint32(min(max(int(u.Row)+row-journey, 0), world.Height-1)),            //nolint:gosec // On the map.
		})
	}
	return orders, nil
}

// faraway sends all units of a nation to one place anywhere on the map, which costs the longest searches.
func (c *crowd) faraway(view *pb.ViewSnapshot) ([]*pb.MoveUnits, error) {
	var units []uint64
	for _, u := range view.Units {
		if u.Owner == view.Nation {
			units = append(units, u.Id)
		}
	}
	column, err := c.draw(world.Width)
	if err != nil {
		return nil, err
	}
	row, err := c.draw(world.Height)
	if err != nil {
		return nil, err
	}
	return []*pb.MoveUnits{{Units: units, Column: uint32(column), Row: uint32(row)}}, nil //nolint:gosec // On the map.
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
	ticks, copies, hashes, audits []time.Duration
	// held and total are how long a preview of standing orders held the match up, and took in all.
	held, total []time.Duration
	plans       int
	// marching is how many units had a way to go by the rules when the scenario ended.
	marching int
}

// measure runs ticks as a match does. The audit of the ledger, the copy for a snapshot and the hash for the log are parts of
// the tick that they follow, because they hold up the match in the same way.
func measure(c *crowd, ticks, snapshotEvery int) (result, error) {
	r := result{ticks: make([]time.Duration, 0, ticks)}
	move := c.move
	if c.scenario.orders != nil {
		move = func() error { return nil }
	}
	for range ticks {
		if err := c.heal(); err != nil {
			return r, err
		}
		// What players send is no part of the tick. Carrying out their orders is.
		if c.scenario.orders != nil {
			if err := c.order(); err != nil {
				return r, err
			}
		}
		start := time.Now()
		if err := errors.Join(move(), c.Step()); err != nil {
			return r, err
		}
		if c.Tick()%kernel.Tick(kernel.Economy) == 0 {
			auditing := time.Now()
			if found := c.Audit(); len(found) > 0 {
				return r, fmt.Errorf("the ledger does not add up at tick %d: %+v", c.Tick(), found)
			}
			r.audits = append(r.audits, time.Since(auditing))
		}
		if c.Tick()%match.HashEvery == 0 {
			hashing := time.Now()
			if _, err := c.Hash(); err != nil {
				return r, err
			}
			r.hashes = append(r.hashes, time.Since(hashing))
		}
		if int(c.Tick())%snapshotEvery == 0 {
			copying := time.Now()
			if c.Tick()%match.HashEvery != 0 { // Otherwise the snapshot uses the hash from above.
				if _, err := c.Hash(); err != nil {
					return r, err
				}
			}
			if _, err := c.Capture(); err != nil {
				return r, err
			}
			r.copies = append(r.copies, time.Since(copying))
		}
		r.ticks = append(r.ticks, time.Since(start))
	}
	r.plans = c.plans
	if err := r.preview(c); err != nil {
		return r, err
	}
	for range c.State().Military.Marches() {
		r.marching++
	}
	return r, nil
}

// preview measures previews of a rule that looks at all land units, for each nation one.
func (r *result) preview(c *crowd) error {
	draft := &pb.PreviewOrders{Draft: &pb.PutRule{On: true, Kind: &pb.PutRule_FallBack{FallBack: &pb.FallBackRule{
		Scope:           &pb.UnitScope{Units: &pb.UnitScope_Branch{Branch: pb.UnitBranch_UNIT_BRANCH_LAND}},
		StrengthPercent: orders.MaxFallBack,
	}}}}
	for seat := range kernel.Seat(kernel.MaxSeats) {
		start := time.Now()
		run, ok, err := c.PreviewOrders(seat+1, draft)
		if err != nil || !ok {
			return errors.Join(err, fmt.Errorf("no preview for seat %d", seat+1))
		}
		r.held = append(r.held, time.Since(start))
		if _, err := run(); err != nil {
			return err
		}
		r.total = append(r.total, time.Since(start))
	}
	return nil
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
	if len(r.hashes) > 0 {
		slices.Sort(r.hashes)
		text += line("hash p50", percentile(r.hashes, 50)) + line("hash max", r.hashes[len(r.hashes)-1])
	}
	if len(r.audits) > 0 {
		slices.Sort(r.audits)
		text += line("audit p50", percentile(r.audits, 50)) + line("audit max", r.audits[len(r.audits)-1])
	}
	if len(r.held) > 0 {
		text += line("copy for a preview", slices.Max(r.held)) + line("whole preview", slices.Max(r.total))
	}
	if r.plans > 0 {
		text += fmt.Sprintf("  %-20s %8d\n", "paths planned", r.plans)
	} else {
		text += fmt.Sprintf("  %-20s %8d\n", "units on their way", r.marching)
	}
	return text + fmt.Sprintf("  target: p99 under %v, %s\n", target, verdict)
}

// percentile returns the smallest value that p percent of the sorted values do not exceed.
func percentile(sorted []time.Duration, p int) time.Duration {
	return sorted[max(0, (len(sorted)*p+99)/100-1)]
}
