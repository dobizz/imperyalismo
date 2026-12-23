package vision

import "github.com/dobizz/imperyalismo/server/internal/sim/world"

// indexOf returns the place of a hex in a table with an entry for each hex.
func indexOf(h world.Hex) int32 {
	return int32(h.Row()*world.Width + h.Col()) //nolint:gosec // Below 54,000.
}

// hexAt is the reverse of indexOf.
func hexAt(i int32) world.Hex {
	h, _ := world.HexAt(int(i)%world.Width, int(i)/world.Width) // Every index is on the map.
	return h
}

// disc is all hexes within radius steps of a centre: the same as [world.Hex.Range], but without
// allocating, because it is used for every unit that moves. A negative radius counts as 0.
type disc struct {
	centre world.Hex
	radius int
}

// row returns the hexes of the disc in one row, as the first column and the number of hexes. They may go
// on past the last column at column 0.
func (d disc) row(row int) (col, count int) {
	radius := min(max(d.radius, 0), world.Width+world.Height) // The largest covers the whole map.
	dr := row - d.centre.Row()
	if dr < -radius || dr > radius {
		return 0, 0
	}
	// In axial coordinates the disc is |dq| <= radius and |dq + dr| <= radius.
	first := max(-radius, -radius-dr)
	col = d.centre.Col() + first + row/2 - d.centre.Row()/2
	for col < 0 { // It is never more than the column of the centre.
		col += world.Width
	}
	return col, min(min(radius, radius-dr)-first+1, world.Width)
}

// appendDisc appends the indexes of all hexes in a disc, in no useful order. It leaves out those that
// are in another disc too, unless that is nil.
func appendDisc(list []int32, d disc, except *disc) []int32 {
	radius := min(max(d.radius, 0), world.Height)
	for row := max(0, d.centre.Row()-radius); row <= min(world.Height-1, d.centre.Row()+radius); row++ {
		col, count := d.row(row)
		if except == nil {
			list = appendRow(list, row, col, 0, count)
			continue
		}
		start, skipped := except.row(row)
		// Count columns from col. The other disc then has those from start to end, and also those up to
		// end - world.Width, because the map wraps.
		if start -= col; start < 0 {
			start += world.Width
		}
		end := start + skipped
		list = appendRow(list, row, col, max(0, end-world.Width), min(start, count))
		list = appendRow(list, row, col, end, count)
	}
	return list
}

// appendRow appends the hexes of a row from one column up to but not including another. Columns count
// from col and may go on past the last one.
func appendRow(list []int32, row, col, from, to int) []int32 {
	for c := col + from; c < col+to; c++ {
		i := row*world.Width + c
		if c >= world.Width {
			i -= world.Width
		}
		list = append(list, int32(i)) //nolint:gosec // Below 54,000.
	}
	return list
}
