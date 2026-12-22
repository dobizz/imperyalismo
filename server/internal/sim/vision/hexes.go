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

// appendDisc appends the indexes of all hexes within radius steps, in no useful order. It gives the
// same hexes as [world.Hex.Range], without allocating, because it runs for every unit that moves. A
// negative radius counts as 0.
func appendDisc(list []int32, centre world.Hex, radius int) []int32 {
	radius = min(max(radius, 0), world.Width+world.Height) // The largest covers the whole map.
	for row := max(0, centre.Row()-radius); row <= min(world.Height-1, centre.Row()+radius); row++ {
		// In axial coordinates the disc is |dq| <= radius and |dq + dr| <= radius.
		dr := row - centre.Row()
		first := max(-radius, -radius-dr)
		count := min(min(radius, radius-dr)-first+1, world.Width)
		col := (centre.Col() + first + row/2 - centre.Row()/2) % world.Width
		if col < 0 {
			col += world.Width
		}
		for range count {
			list = append(list, int32(row*world.Width+col)) //nolint:gosec // Below 54,000.
			if col++; col == world.Width {
				col = 0
			}
		}
	}
	return list
}
