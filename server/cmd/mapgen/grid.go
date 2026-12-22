package main

import "github.com/dobizz/imperyalismo/server/internal/content"

// The projection is equirectangular: a hex is 1 degree of longitude wide and rows are 0.9 degrees of
// latitude apart. All angles are whole numbers of microdegrees, so no result depends on how a
// processor rounds.
const (
	width  = content.MapWidth
	height = content.MapHeight

	degree    = 1_000_000
	northEdge = 78 * degree
	southEdge = northEdge - height*rowHeight
	seam      = -169 * degree // the western edge of even rows, in the Bering Strait
	rowHeight = 900_000
	fullTurn  = 360 * degree
)

// point is a place on Earth in microdegrees.
type point struct{ lon, lat int64 }

// hex is the index of a hex: row*width + col.
type hex int

func (h hex) row() int { return int(h) / width }
func (h hex) col() int { return int(h) % width }

func at(row, col int) hex { return hex(row*width + mod(col, width)) }

func mod[T int | int64](a, b T) T { return (a%b + b) % b }

func abs[T int | int64](a T) T { return max(a, -a) }

// shift is how far row lies to the east of an even row, in microdegrees.
func shift(row int) int64 { return int64(row%2) * degree / 2 }

// hexAt returns the hex that holds p, or false if p is north or south of the map. It treats each hex
// as a rectangle, like a brick in a wall, which differs from the hexagon only at the corners.
func hexAt(p point) (hex, bool) {
	if p.lat > northEdge || p.lat <= southEdge {
		return 0, false
	}
	row := int((northEdge - p.lat) / rowHeight)
	return at(row, int(mod(p.lon-seam-shift(row), fullTurn)/degree)), true
}

// eachCell calls visit for every cell of a wide x high grid that covers the world, with the index of
// the cell and its hex. Position returns the place of a cell. It leaves out cells beyond the map.
func eachCell(wide, high int, position func(x, y int) point, visit func(i int, h hex)) {
	var cols [2][]int // the columns of a row of cells, in even and in odd rows of hexes
	for odd := range cols {
		for x := range wide {
			lon := position(x, 0).lon
			cols[odd] = append(cols[odd], int(mod(lon-seam-shift(odd), fullTurn)/degree))
		}
	}
	for y := range high {
		h, ok := hexAt(position(0, y))
		if !ok {
			continue
		}
		for x, col := range cols[h.row()%2] {
			visit(y*wide+x, hex(h.row()*width+col))
		}
	}
}

// center returns the middle of h.
func (h hex) center() point {
	row := h.row()
	lon := seam + shift(row) + int64(h.col())*degree + degree/2
	return point{mod(lon+fullTurn/2, fullTurn) - fullTurn/2, northEdge - int64(row)*rowHeight - rowHeight/2}
}

// neighbors returns the hexes next to h: six, or four in the first and last row.
func (h hex) neighbors() []hex {
	row, col := h.row(), h.col()
	east := row % 2 // odd rows lie half a hex further east
	out := make([]hex, 0, 6)
	out = append(out, at(row, col-1), at(row, col+1))
	for _, r := range [2]int{row - 1, row + 1} {
		if r >= 0 && r < height {
			out = append(out, at(r, col-1+east), at(r, col+east))
		}
	}
	return out
}

// distance is the number of steps from a to b, the shorter way round the world.
func distance(a, b hex) int {
	rows := abs(a.row() - b.row())
	// Column positions in half hexes. Each step to another row may also move half a hex sideways.
	x := mod(2*a.col()+a.row()%2-2*b.col()-b.row()%2, 2*width)
	x = min(x, 2*width-x)
	return rows + max(0, (x-rows)/2)
}

// cosine returns the cosine of a latitude in millionths, from Bhaskara's approximation. It is within
// 0.2% of the true value and needs no floating point.
func cosine(lat int64) int64 {
	x := lat / 1000 // millidegrees
	square := x * x
	half := int64(180_000 * 180_000)
	return (half - 4*square) * 1000 / ((half + square) / 1000)
}

// groundDistance returns a number that grows with the distance between two nearby points.
func groundDistance(a, b point) int64 {
	dLon := mod(a.lon-b.lon+fullTurn/2, fullTurn) - fullTurn/2
	dLat := a.lat - b.lat
	dLon = dLon * cosine((a.lat+b.lat)/2) / 1_000_000
	return dLon*dLon + dLat*dLat
}

// areas splits the map into connected areas of hexes with the same label. It leaves out hexes with a
// negative label. The areas are ordered by their first hex, which is the lowest one in the area.
func areas(label []int) [][]hex {
	var out [][]hex
	seen := make([]bool, len(label))
	for h := range hex(len(label)) {
		if seen[h] || label[h] < 0 {
			continue
		}
		seen[h] = true
		area := []hex{h}
		for i := 0; i < len(area); i++ {
			for _, n := range area[i].neighbors() {
				if !seen[n] && label[n] == label[h] {
					seen[n] = true
					area = append(area, n)
				}
			}
		}
		out = append(out, area)
	}
	return out
}

// labels gives every hex for which in is true the label 0, and every other hex -1.
func labels(in func(hex) bool) []int {
	out := make([]int, width*height)
	for h := range out {
		if !in(hex(h)) {
			out[h] = -1
		}
	}
	return out
}
