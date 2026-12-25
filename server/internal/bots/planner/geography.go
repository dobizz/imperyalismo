package planner

import (
	"container/heap"
	"slices"
	"strconv"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// place is a hex of the map: its row times the width of the map plus its column. The map wraps from east to west.
type place int32

func placeAt(column, row uint32) place {
	return place(row*content.MapWidth + column) //nolint:gosec // The map has 54,000 hexes.
}

func (p place) column() int { return int(p) % content.MapWidth }
func (p place) row() int    { return int(p) / content.MapWidth }

func (p place) key() string { return strconv.Itoa(int(p)) }

func abs(n int) int { return max(n, -n) }

// distance is the fewest steps between two places, over land and sea alike.
func (p place) distance(to place) int {
	// In half hexes, because odd rows sit half a hex further east.
	dx := abs(2*p.column() + p.row()&1 - 2*to.column() - to.row()&1)
	dx = min(dx, 2*content.MapWidth-dx)
	dy := abs(p.row() - to.row())
	return dy + max(0, dx-dy)/2
}

// around returns the places next to one, always in the same order.
func (p place) around() []place {
	list := make([]place, 0, 6)
	column, row := p.column(), p.row()
	add := func(c, r int) {
		if r >= 0 && r < content.MapHeight {
			list = append(list, place(r*content.MapWidth+(c+content.MapWidth)%content.MapWidth)) //nolint:gosec // On the map.
		}
	}
	shift := row & 1
	add(column+1, row)
	add(column+shift, row-1)
	add(column+shift-1, row-1)
	add(column-1, row)
	add(column+shift-1, row+1)
	add(column+shift, row+1)
	return list
}

// farthest is the cost of the longest way that the planner looks at, where 100 is a hex of plains. Pikemen take 25
// minutes for it.
const farthest = 2500

// atlas is the land as the nation knows it. It follows from the view alone, and is kept only to save time.
type atlas struct {
	terrain []uint8
	known   int // Hexes.
	ways    map[place]ways
}

// ways holds what it costs to go to one place from each place that is not too far away.
type ways map[place]int64

// update takes the terrain of a view. Terrain never changes, so there is nothing to do unless more is known.
func (a *atlas) update(runs []*pb.HexRun) {
	known := 0
	for _, r := range runs {
		known += len(r.GetTerrain())
	}
	if known == a.known && a.terrain != nil {
		return
	}
	a.terrain, a.known, a.ways = make([]uint8, content.MapWidth*content.MapHeight), known, map[place]ways{}
	for _, r := range runs {
		start := int(placeAt(r.GetColumn(), r.GetRow()))
		for i, t := range r.GetTerrain() {
			a.terrain[start+i] = uint8(t) //nolint:gosec // A dozen kinds.
		}
	}
}

func (a *atlas) at(p place) pb.Terrain { return pb.Terrain(a.terrain[p]) }

func (a *atlas) sea(p place) bool {
	t := a.at(p)
	return t == pb.Terrain_TERRAIN_COAST || t == pb.Terrain_TERRAIN_OCEAN
}

// to returns the ways over known land to a place.
func (a *atlas) to(goal place, r *rules) ways {
	if w := a.ways[goal]; w != nil {
		return w
	}
	w, open := ways{goal: 0}, &frontier{{0, goal}}
	for open.Len() > 0 {
		next := heap.Pop(open).(stop)
		if next.cost > w[next.at] {
			continue
		}
		enter := r.enter[a.at(next.at)]
		if enter == 0 {
			continue
		}
		cost := next.cost + enter
		if cost > farthest {
			continue
		}
		for _, p := range next.at.around() {
			if r.enter[a.at(p)] == 0 {
				continue
			}
			if old, ok := w[p]; !ok || cost < old {
				w[p] = cost
				heap.Push(open, stop{cost, p})
			}
		}
	}
	a.ways[goal] = w
	return w
}

// stop is a place that a search has reached.
type stop struct {
	cost int64
	at   place
}

// frontier is what a search has still to look at, the cheapest first.
type frontier []stop

func (f frontier) Len() int           { return len(f) }
func (f frontier) Less(i, j int) bool { return f[i].cost < f[j].cost }
func (f frontier) Swap(i, j int)      { f[i], f[j] = f[j], f[i] }
func (f *frontier) Push(x any)        { *f = append(*f, x.(stop)) }
func (f *frontier) Pop() any {
	last := (*f)[len(*f)-1]
	*f = (*f)[:len(*f)-1]
	return last
}

// runAt returns the stretch of hexes of a view that a place is in, or nil. They are sorted.
func runAt(runs []*pb.HexRun, p place) *pb.HexRun {
	i, found := slices.BinarySearchFunc(runs, p, func(r *pb.HexRun, p place) int {
		return int(placeAt(r.GetColumn(), r.GetRow()) - p)
	})
	if !found {
		i--
	}
	if i < 0 || int(p-placeAt(runs[i].GetColumn(), runs[i].GetRow())) >= len(runs[i].GetTerrain()) {
		return nil
	}
	return runs[i]
}

// reach is where the supply of the nation reaches, as in the view: how many hexes to skip, and how many to take.
type reach []uint32

func (r reach) has(p place) bool {
	end := uint32(0)
	for i := 0; i+1 < len(r); i += 2 {
		start := end + r[i]
		if end = start + r[i+1]; uint32(p) < end { //nolint:gosec // Never negative.
			return uint32(p) >= start //nolint:gosec // Never negative.
		}
	}
	return false
}
