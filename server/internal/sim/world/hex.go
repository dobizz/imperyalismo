package world

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// The size of the map in hexes. It is the size that map content is written for.
const (
	Width  = content.MapWidth
	Height = content.MapHeight
)

// ErrOffMap reports a row north or south of the map.
var ErrOffMap = errors.New("hex is off the map")

// Hex is a position on the map. The map wraps from east to west but not from north to south.
//
// Hexes have a point at the top and lie in straight rows. Column 0 is the western edge and row 0 the
// northern one. Odd rows sit half a hex further east than even rows ("odd-r" offset coordinates).
//
// Every Hex is on the map and has one representation, so == and map keys work across the seam. The
// zero value is column 0, row 0. The method follows https://www.redblobgames.com/grids/hexagons/.
type Hex struct {
	col, row int
}

// HexAt returns the hex at a column and row. Any column is accepted and wrapped onto the map, so
// column -1 is column 359. It returns ErrOffMap if the row is not on the map.
func HexAt(col, row int) (Hex, error) {
	if row < 0 || row >= Height {
		return Hex{}, fmt.Errorf("%w: row %d", ErrOffMap, row)
	}
	return Hex{wrap(col), row}, nil
}

// Col returns the column, from 0 to Width-1.
func (h Hex) Col() int { return h.col }

// Row returns the row, from 0 to Height-1.
func (h Hex) Row() int { return h.row }

// neighbourSteps holds the axial (q, r) steps east, north-east, north-west, west, south-west and
// south-east. Results depend on this order, so it must not change.
var neighbourSteps = [6][2]int{{1, 0}, {1, -1}, {0, -1}, {-1, 0}, {-1, 1}, {0, 1}}

// Neighbours returns the adjacent hexes, always in the order east, north-east, north-west, west,
// south-west, south-east. Rows 0 and Height-1 have four, because nothing lies beyond them.
func (h Hex) Neighbours() []Hex {
	result := make([]Hex, 0, len(neighbourSteps))
	for direction := range neighbourSteps {
		if n, ok := h.neighbour(direction); ok {
			result = append(result, n)
		}
	}
	return result
}

// neighbour returns the adjacent hex in a direction, which is an index of neighbourSteps, and
// whether it is on the map.
func (h Hex) neighbour(direction int) (Hex, bool) {
	step := neighbourSteps[direction]
	row := h.row + step[1]
	if row < 0 || row >= Height {
		return Hex{}, false
	}
	// The same as fromAxial, without its division: the column is at most one off the map.
	col := h.col + step[0] + row/2 - h.row/2
	if col < 0 {
		col += Width
	} else if col >= Width {
		col -= Width
	}
	return Hex{col, row}, true
}

// Distance returns the fewest steps between two hexes, going across the seam if that is shorter.
func (h Hex) Distance(to Hex) int {
	// Measured in half hexes, so that odd rows can sit half a hex further east.
	dx := abs((2*h.col + h.row&1) - (2*to.col + to.row&1))
	dx = min(dx, 2*Width-dx)
	dy := abs(h.row - to.row)
	// Each step to another row also moves half a hex sideways. The rest takes whole steps.
	return dy + max(0, dx-dy)/2
}

// Range returns every hex within radius steps, including h itself, sorted by row and then column.
// It is empty if radius is negative.
func (h Hex) Range(radius int) []Hex {
	radius = min(radius, Width+Height) // Already the whole map. Prevents overflow below.
	var result []Hex
	q := axialQ(h.col, h.row)
	for row := max(0, h.row-radius); row <= min(Height-1, h.row+radius); row++ {
		dr := row - h.row
		// In axial coordinates the range is |dq| <= radius and |dq + dr| <= radius.
		first := max(-radius, -radius-dr)
		count := min(radius, radius-dr) - first + 1
		start := 0
		if count >= Width {
			count = Width
		} else {
			start = fromAxial(q+first, row).col
		}
		// Hexes past the eastern edge continue from column 0, so they sort first.
		for col := range start + count - Width {
			result = append(result, Hex{col, row})
		}
		for col := start; col < min(Width, start+count); col++ {
			result = append(result, Hex{col, row})
		}
	}
	return result
}

// Line returns the hexes on a straight line between two hexes, including both ends. It takes the
// shortest way round, so it has Distance+1 hexes and each is next to the one before.
//
// A line from b to a is the reverse of the line from a to b, so sight along it is mutual. If both
// ways round are equally long, the line runs east from the end that sorts first by row and column.
func (h Hex) Line(to Hex) []Hex {
	dq, dr, distance := h.nearest(to)
	result := make([]Hex, 0, distance+1)
	result = append(result, h)

	// Step i is exactly i/distance of the way. Positions are kept as integer multiples of 1/unit.
	// Where the line runs along an edge between two hexes, the nudge of (1, 2, -3) units always
	// picks the same side. Points off an edge are at least nudgeScale units from one, and the nudge
	// moves them at most 5 units towards it, so no other result changes.
	const nudgeScale = 16
	unit := distance * nudgeScale
	q := axialQ(h.col, h.row)
	for i := 1; i <= distance; i++ {
		stepQ, stepR := roundHex(i*dq*nudgeScale+1, i*dr*nudgeScale+2, unit)
		result = append(result, fromAxial(q+stepQ, h.row+stepR))
	}
	return result
}

// nearest returns the axial steps from h to the closest copy of a hex on the unrolled map, and
// their distance. Copies are Width columns apart.
func (h Hex) nearest(to Hex) (dq, dr, distance int) {
	dr = to.row - h.row
	eastward := h.row < to.row || (h.row == to.row && h.col < to.col)
	distance = Width + Height // Further than any two hexes.

	// From west to east, so that the last of two equally close copies is the eastern one.
	for _, shift := range [3]int{-Width, 0, Width} {
		q := axialQ(to.col+shift, to.row) - axialQ(h.col, h.row)
		d := max(abs(q), abs(dr), abs(q+dr))
		if d < distance || (d == distance && eastward) {
			dq, distance = q, d
		}
	}
	return dq, dr, distance
}

// roundHex returns the hex containing the axial point (q/unit, r/unit).
func roundHex(q, r, unit int) (roundQ, roundR int) {
	s := -q - r
	roundQ, roundR = roundDiv(q, unit), roundDiv(r, unit)
	roundS := roundDiv(s, unit)
	// The three must sum to zero. If not, recompute the one that rounding moved the furthest.
	errQ, errR, errS := abs(roundQ*unit-q), abs(roundR*unit-r), abs(roundS*unit-s)
	switch {
	case errQ > errR && errQ > errS:
		roundQ = -roundR - roundS
	case errR > errS:
		roundR = -roundQ - roundS
	}
	return roundQ, roundR
}

// axialQ returns the axial q of a column in a row. The axial r is the row itself.
func axialQ(col, row int) int { return col - row/2 }

// fromAxial returns the hex at an axial position, which must be on a row of the map.
func fromAxial(q, row int) Hex { return Hex{wrap(q + row/2), row} }

func wrap(col int) int { return ((col % Width) + Width) % Width }

// roundDiv returns n ÷ d to the nearest integer. d must be positive.
func roundDiv(n, d int) int {
	if n < 0 {
		return -((-2*n + d) / (2 * d))
	}
	return (2*n + d) / (2 * d)
}

func abs(v int) int { return max(v, -v) }
