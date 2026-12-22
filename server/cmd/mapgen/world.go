package main

import (
	"container/heap"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// townReach is how many hexes a town may move to reach land.
const townReach = 2

// world is the finished map.
type world struct {
	terrain []byte
	towns   []town
	townAt  []hex // the hex of each town
	seas    []sea
	owner   []int    // for each hex, an index into towns, or into seas if the hex is water
	notes   []string // what the author of the tables may want to know
}

// buildWorld reads the committed tables and layers and divides the map into provinces.
func buildWorld(dir string) (*world, error) {
	l, err := readLayers(dir)
	if err != nil {
		return nil, err
	}
	towns, townErr := readTowns(dir)
	seas, seaErr := readSeas(dir)
	overrides, overrideErr := readOverrides(dir)
	if err := errors.Join(townErr, seaErr, overrideErr); err != nil {
		return nil, err
	}
	return newWorld(l, overrides, towns, seas)
}

func newWorld(l *layers, overrides map[hex]override, towns []town, seas []sea) (*world, error) {
	terrain, notes, err := makeTerrain(l, overrides, seas)
	if err != nil {
		return nil, err
	}
	w := &world{terrain: terrain, towns: towns, seas: seas, owner: make([]int, len(terrain)), notes: notes}
	for h := range w.owner {
		w.owner[h] = -1
	}
	if err := w.placeTowns(); err != nil {
		return nil, err
	}
	w.grow(w.townAt, landCost)
	w.adoptIslands()

	starts := make([]hex, len(seas))
	for i, s := range seas {
		starts[i], _ = hexAt(s.at) // checked by makeTerrain
		if other := w.owner[starts[i]]; other >= 0 {
			return nil, fmt.Errorf("seas %s and %s start on the same hex", seas[other].key, s.key)
		}
		w.owner[starts[i]] = i
	}
	w.grow(starts, seaCost)
	return w, nil
}

// placeTowns finds a land hex for each town. Towns on land stay where they are. Then each town on
// water moves, in order of the keys, to the nearest land hex that is still free.
func (w *world) placeTowns() error {
	var problems []error
	w.townAt = make([]hex, len(w.towns))
	taken := map[hex]int{}
	var afloat []int
	for i, t := range w.towns {
		h, ok := hexAt(t.at)
		if !ok {
			problems = append(problems, fmt.Errorf("town %s is outside the map", t.key))
			continue
		}
		if isWater(w.terrain[h]) {
			afloat = append(afloat, i)
			continue
		}
		if other, ok := taken[h]; ok {
			problems = append(problems, fmt.Errorf("towns %s and %s are both on row %d, column %d",
				w.towns[other].key, t.key, h.row(), h.col()))
			continue
		}
		taken[h], w.townAt[i] = i, h
	}
	for _, i := range afloat {
		t := w.towns[i]
		from, _ := hexAt(t.at)
		best, found := hex(0), false
		last := hex(min(height, from.row()+townReach+1) * width)
		for h := hex(max(0, from.row()-townReach) * width); h < last; h++ {
			if _, used := taken[h]; used || isWater(w.terrain[h]) || distance(from, h) > townReach {
				continue
			}
			if !found || groundDistance(t.at, h.center()) < groundDistance(t.at, best.center()) {
				best, found = h, true
			}
		}
		if !found {
			problems = append(problems, fmt.Errorf("town %s at %s has no free land within %d hexes",
				t.key, t.at, townReach))
			continue
		}
		taken[best], w.townAt[i] = i, best
		w.notes = append(w.notes, fmt.Sprintf("Moved town %s from water at %s to land at %s", t.key, t.at, best.center()))
	}
	return errors.Join(problems...)
}

// landCost is the effort to enter a hex. Provinces therefore tend to end at mountains and deserts.
// It returns 0 for a hex that cannot be entered.
func landCost(terrain byte) int {
	switch terrain {
	case 'p', 'a':
		return 10
	case 'f':
		return 14
	case 'h', 't':
		return 18
	case 'j', 'd', 's':
		return 22
	case 'm':
		return 34
	}
	return 0
}

func seaCost(terrain byte) int {
	if isWater(terrain) {
		return 1
	}
	return 0
}

// step is a claim of an owner on a hex.
type step struct {
	cost, owner int
	to          hex
}

// frontier is a heap of claims: cheapest first, then lowest owner, then lowest hex.
type frontier []step

func (f frontier) Len() int { return len(f) }

func (f frontier) Less(i, j int) bool {
	a, b := f[i], f[j]
	if a.cost != b.cost {
		return a.cost < b.cost
	}
	if a.owner != b.owner {
		return a.owner < b.owner
	}
	return a.to < b.to
}

func (f frontier) Swap(i, j int) { f[i], f[j] = f[j], f[i] }

func (f *frontier) Push(x any) { *f = append(*f, x.(step)) }

func (f *frontier) Pop() any {
	last := len(*f) - 1
	x := (*f)[last]
	*f = (*f)[:last]
	return x
}

// grow gives every hex that can be reached from starts to the owner with the cheapest way to it. A hex
// is only claimed from a neighbour with the same owner, so what an owner gets is connected.
func (w *world) grow(starts []hex, cost func(terrain byte) int) {
	queue := &frontier{}
	for owner, h := range starts {
		w.owner[h] = -1
		heap.Push(queue, step{0, owner, h})
	}
	for queue.Len() > 0 {
		s := heap.Pop(queue).(step)
		if w.owner[s.to] >= 0 {
			continue
		}
		w.owner[s.to] = s.owner
		for _, n := range s.to.neighbors() {
			if c := cost(w.terrain[n]); c > 0 && w.owner[n] < 0 {
				heap.Push(queue, step{s.cost + c, s.owner, n})
			}
		}
	}
}

// adoptIslands gives each landmass without a town, as a whole, to the town that is the fewest hexes
// from any part of it. The first key wins a tie.
func (w *world) adoptIslands() {
	for _, area := range areas(labels(func(h hex) bool { return !isWater(w.terrain[h]) && w.owner[h] < 0 })) {
		best, nearest := 0, width+height
		for i, t := range w.townAt {
			for _, h := range area {
				if d := distance(h, t); d < nearest {
					best, nearest = i, d
				}
			}
		}
		for _, h := range area {
			w.owner[h] = best
		}
	}
}

// provinces returns the map as game content: land first, then sea, each in order of the keys.
func (w *world) provinces() []content.Province {
	out := make([]content.Province, 0, len(w.towns)+len(w.seas))
	for i, t := range w.towns {
		out = append(out, content.Province{
			Header:     content.Header{Key: t.key, Name: t.province},
			Historical: content.Historical{Sources: t.sources, Accuracy: content.Accuracy{Circa: t.circa}},
			Type:       content.ProvinceLand,
			Culture:    t.culture,
			Town:       content.Town{Name: t.name, Row: int64(w.townAt[i].row()), Col: int64(w.townAt[i].col())},
		})
	}
	for _, s := range w.seas {
		out = append(out, content.Province{
			Header:     content.Header{Key: s.key, Name: s.name},
			Historical: content.Historical{Sources: s.sources},
			Type:       content.ProvinceSea,
		})
	}
	last := -1
	for h := range hex(len(w.terrain)) {
		i := w.owner[h]
		if isWater(w.terrain[h]) {
			i += len(w.towns)
		}
		tiles := &out[i].Tiles
		if i == last && h.col() > 0 {
			(*tiles)[len(*tiles)-1].Terrain += string(w.terrain[h])
		} else {
			*tiles = append(*tiles, content.TileRun{
				Row: int64(h.row()), Col: int64(h.col()), Terrain: string(w.terrain[h]),
			})
		}
		last = i
	}
	return slices.Clip(out)
}
