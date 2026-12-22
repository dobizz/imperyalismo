package world

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
)

func at(col, row int) Hex {
	h, err := HexAt(col, row)
	if err != nil {
		panic(err)
	}
	return h
}

func allHexes() []Hex {
	hexes := make([]Hex, 0, Width*Height)
	for row := range Height {
		for col := range Width {
			hexes = append(hexes, at(col, row))
		}
	}
	return hexes
}

// origins are awkward places: both poles, both sides of the seam, both row parities, the middle.
var origins = []Hex{
	at(0, 0), at(359, 0), at(0, 1), at(359, 1), at(180, 74), at(179, 75), at(0, 148), at(359, 149),
}

func TestHexAt(t *testing.T) {
	tests := []struct {
		col, row         int
		wantCol, wantRow int
		err              error
	}{
		{0, 0, 0, 0, nil},
		{359, 149, 359, 149, nil},
		{360, 5, 0, 5, nil},
		{-1, 5, 359, 5, nil},
		{-721, 5, 359, 5, nil},
		{math.MaxInt64, 5, 7, 5, nil},
		{math.MinInt64, 5, 352, 5, nil},
		{0, -1, 0, 0, ErrOffMap},
		{0, 150, 0, 0, ErrOffMap},
		{0, math.MinInt64, 0, 0, ErrOffMap},
	}
	for _, tt := range tests {
		h, err := HexAt(tt.col, tt.row)
		if h.Col() != tt.wantCol || h.Row() != tt.wantRow || !errors.Is(err, tt.err) {
			t.Errorf("HexAt(%d, %d) = %v, %v; want {%d %d}, %v",
				tt.col, tt.row, h, err, tt.wantCol, tt.wantRow, tt.err)
		}
	}
	if at(360, 5) != at(0, 5) {
		t.Error("the same hex has two representations")
	}
}

func TestNeighboursOrder(t *testing.T) {
	tests := []struct {
		name string
		hex  Hex
		want []Hex // East, north-east, north-west, west, south-west, south-east.
	}{
		{"even row", at(10, 10), []Hex{at(11, 10), at(10, 9), at(9, 9), at(9, 10), at(9, 11), at(10, 11)}},
		{"odd row", at(10, 11), []Hex{at(11, 11), at(11, 10), at(10, 10), at(9, 11), at(10, 12), at(11, 12)}},
		{"west of the seam", at(359, 11), []Hex{at(0, 11), at(0, 10), at(359, 10), at(358, 11), at(359, 12), at(0, 12)}},
		{"east of the seam", at(0, 10), []Hex{at(1, 10), at(0, 9), at(359, 9), at(359, 10), at(359, 11), at(0, 11)}},
		{"north pole", at(0, 0), []Hex{at(1, 0), at(359, 0), at(359, 1), at(0, 1)}},
		{"south pole", at(359, 149), []Hex{at(0, 149), at(0, 148), at(359, 148), at(358, 149)}},
	}
	for _, tt := range tests {
		if got := tt.hex.Neighbours(); !slices.Equal(got, tt.want) {
			t.Errorf("%s: neighbours of %v = %v, want %v", tt.name, tt.hex, got, tt.want)
		}
	}
}

func TestNeighboursAreMutual(t *testing.T) {
	for _, h := range allHexes() {
		neighbours := h.Neighbours()
		want := 6
		if h.Row() == 0 || h.Row() == Height-1 {
			want = 4
		}
		if len(neighbours) != want {
			t.Fatalf("%v has %d neighbours, want %d", h, len(neighbours), want)
		}
		for i, n := range neighbours {
			if n == h || slices.Contains(neighbours[:i], n) || !slices.Contains(n.Neighbours(), h) {
				t.Fatalf("%v and its neighbour %v do not match", h, n)
			}
		}
	}
}

func TestDistance(t *testing.T) {
	tests := []struct {
		a, b Hex
		want int
	}{
		{at(5, 5), at(5, 5), 0},
		{at(359, 7), at(0, 7), 1},
		{at(350, 7), at(10, 7), 20},
		{at(0, 7), at(180, 7), 180},
		{at(0, 7), at(181, 7), 179},
		{at(0, 0), at(0, 149), 149},
		{at(0, 0), at(180, 149), 254},
	}
	for _, tt := range tests {
		if got := tt.a.Distance(tt.b); got != tt.want {
			t.Errorf("distance %v to %v = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

// A breadth-first search over Neighbours gives the true number of steps to every hex.
func TestDistanceMatchesSearch(t *testing.T) {
	t.Parallel()
	hexes := allHexes()
	for _, origin := range origins {
		t.Run(fmt.Sprint(origin), func(t *testing.T) {
			t.Parallel()
			steps := map[Hex]int{origin: 0}
			for queue := []Hex{origin}; len(queue) > 0; queue = queue[1:] {
				for _, n := range queue[0].Neighbours() {
					if _, seen := steps[n]; !seen {
						steps[n] = steps[queue[0]] + 1
						queue = append(queue, n)
					}
				}
			}
			if len(steps) != len(hexes) {
				t.Fatalf("search reached %d hexes, want %d", len(steps), len(hexes))
			}
			for _, h := range hexes {
				if there, back := origin.Distance(h), h.Distance(origin); there != steps[h] || back != there {
					t.Fatalf("distance %v to %v = %d, back %d; want %d", origin, h, there, back, steps[h])
				}
			}
		})
	}
}

func TestRange(t *testing.T) {
	tests := []struct {
		name   string
		hex    Hex
		radius int
		want   []Hex
	}{
		{"negative", at(5, 5), -1, nil},
		{"most negative", at(5, 5), math.MinInt64, nil},
		{"zero", at(5, 5), 0, []Hex{at(5, 5)}},
		{
			"across the seam", at(0, 10), 1,
			[]Hex{at(0, 9), at(359, 9), at(0, 10), at(1, 10), at(359, 10), at(0, 11), at(359, 11)},
		},
		{"north pole", at(9, 0), 1, []Hex{at(8, 0), at(9, 0), at(10, 0), at(8, 1), at(9, 1)}},
		{"whole map", at(9, 70), 1000, allHexes()},
		{"largest radius", at(9, 70), math.MaxInt64, allHexes()},
	}
	for _, tt := range tests {
		if got := tt.hex.Range(tt.radius); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %d hexes, want %d", tt.name, len(got), len(tt.want))
		}
	}
}

// checkRange compares Range with a scan of the whole map, which is sorted and has no duplicates.
func checkRange(t *testing.T, hexes []Hex, h Hex, radii ...int) {
	t.Helper()
	distances := make([]int, len(hexes))
	for i, other := range hexes {
		distances[i] = h.Distance(other)
	}
	for _, radius := range radii {
		var want []Hex
		for i, other := range hexes {
			if distances[i] <= radius {
				want = append(want, other)
			}
		}
		if got := h.Range(radius); !slices.Equal(got, want) {
			t.Fatalf("range %d of %v has %d hexes and differs from the %d expected", radius, h, len(got), len(want))
		}
	}
}

func TestRangeMatchesScan(t *testing.T) {
	t.Parallel()
	hexes := allHexes()
	for _, h := range origins {
		// 179 to 181 are where a full row first meets itself on the far side of the world.
		checkRange(t, hexes, h, 1, 2, 7, 100, 179, 180, 181, 220, 254, 255)
	}
}

func TestLine(t *testing.T) {
	tests := []struct {
		name string
		a, b Hex
		want []Hex
	}{
		{"one hex", at(5, 5), at(5, 5), []Hex{at(5, 5)}},
		{"across the seam", at(358, 4), at(1, 4), []Hex{at(358, 4), at(359, 4), at(0, 4), at(1, 4)}},
		{"across the seam westward", at(1, 4), at(358, 4), []Hex{at(1, 4), at(0, 4), at(359, 4), at(358, 4)}},
		{"diagonal across the seam", at(359, 4), at(0, 6), []Hex{at(359, 4), at(359, 5), at(0, 6)}},
		// Due south runs along the edge between two hexes, and the nudge picks the eastern one.
		{"along an edge", at(5, 4), at(5, 6), []Hex{at(5, 4), at(5, 5), at(5, 6)}},
	}
	for _, tt := range tests {
		if got := tt.a.Line(tt.b); !slices.Equal(got, tt.want) {
			t.Errorf("%s: line = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// With both ways round equally long, the line runs east from the end that sorts first.
func TestLineHalfwayRound(t *testing.T) {
	for _, tt := range []struct{ a, b, second Hex }{
		{at(100, 7), at(280, 7), at(101, 7)},
		{at(300, 7), at(120, 7), at(299, 7)}, // The other end sorts first, so this runs west.
		{at(300, 7), at(120, 9), at(301, 7)}, // The first row sorts first, so this crosses the seam.
	} {
		if got := tt.a.Line(tt.b)[1]; got != tt.second {
			t.Errorf("line %v to %v starts towards %v, want %v", tt.a, tt.b, got, tt.second)
		}
		checkLine(t, tt.a, tt.b)
	}
}

// checkLine checks that a line is connected, shortest, reversible and straight.
func checkLine(t *testing.T, a, b Hex) {
	t.Helper()
	line := a.Line(b)
	distance := a.Distance(b)
	if len(line) != distance+1 || line[0] != a || line[distance] != b {
		t.Fatalf("line %v to %v has the wrong length or ends: %v", a, b, line)
	}
	reversed := b.Line(a)
	slices.Reverse(reversed)
	if !slices.Equal(line, reversed) {
		t.Fatalf("line %v to %v is not the reverse of the way back", a, b)
	}

	// Walk the line, adding up the axial steps. This follows it across the seam.
	path := make([][2]int, len(line))
	for i := 1; i < len(line); i++ {
		from, next := line[i-1], line[i]
		step := [2]int{axialQ(next.col, next.row) - axialQ(from.col, from.row), next.row - from.row}
		if step[0] > Width/2 {
			step[0] -= Width
		} else if step[0] < -Width/2 {
			step[0] += Width
		}
		if !slices.Contains(neighbourSteps[:], step) {
			t.Fatalf("line %v to %v: %v and %v are not adjacent", a, b, from, next)
		}
		path[i] = [2]int{path[i-1][0] + step[0], path[i-1][1] + step[1]}
	}
	// A point lies in a hex exactly when no two of its cube offsets from the centre differ by more
	// than 1. Everything here is multiplied by the distance to stay in integers.
	end := path[distance]
	for i, p := range path {
		q, r := i*end[0]-distance*p[0], i*end[1]-distance*p[1]
		s := -q - r
		if max(abs(q-r), abs(r-s), abs(s-q)) > distance {
			t.Fatalf("line %v to %v: step %d is off the straight line", a, b, i)
		}
	}
}

func TestLineProperties(t *testing.T) {
	t.Parallel()
	hexes := allHexes()
	for _, origin := range origins {
		t.Run(fmt.Sprint(origin), func(t *testing.T) {
			t.Parallel()
			// 11 shares no factor with 360, so this visits every column and both row parities.
			for i := 0; i < len(hexes); i += 11 {
				checkLine(t, origin, hexes[i])
			}
		})
	}
}

func FuzzHex(f *testing.F) {
	hexes := allHexes()
	f.Add(0, 0, 359, 149, 180)
	f.Add(359, 7, 179, 7, 1)
	f.Add(0, 149, 180, 0, 255)
	f.Add(math.MinInt64, 1, math.MaxInt64, 148, -1)
	f.Fuzz(func(t *testing.T, col1, row1, col2, row2, radius int) {
		a, errA := HexAt(col1, row1)
		b, errB := HexAt(col2, row2)
		if offA, offB := row1 < 0 || row1 >= Height, row2 < 0 || row2 >= Height; offA || offB {
			if offA != errors.Is(errA, ErrOffMap) || offB != errors.Is(errB, ErrOffMap) {
				t.Fatalf("rows %d and %d: errors %v and %v", row1, row2, errA, errB)
			}
			return
		}
		if a.Distance(b) != b.Distance(a) || (a.Distance(b) == 0) != (a == b) {
			t.Fatalf("distance between %v and %v is not symmetric", a, b)
		}
		checkLine(t, a, b)
		checkRange(t, hexes, a, radius)
	})
}
