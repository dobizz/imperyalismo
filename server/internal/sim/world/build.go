package world

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// maxProblems is the most problems that an Error lists.
const maxProblems = 100

// Error lists what stops content from forming a world.
type Error struct {
	// Problems holds the first problems, at most 100, in an order that depends only on the input.
	Problems []string
	// Total is the number of problems found.
	Total int
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "invalid world, problems found: %d", e.Total)
	for _, p := range e.Problems {
		b.WriteString("\n" + p)
	}
	if more := e.Total - len(e.Problems); more > 0 {
		fmt.Fprintf(&b, "\nand %d more", more)
	}
	return b.String()
}

func (e *Error) report(format string, args ...any) {
	e.Total++
	if len(e.Problems) < maxProblems {
		e.Problems = append(e.Problems, fmt.Sprintf(format, args...))
	}
}

// New builds the world at the start of a match. The set comes from [content.Load], and nations holds
// the keys of the nations that have a seat, in any order. All minor nations of the content take part too, and
// come after them. Land of other nations has no owner.
//
// It checks what Load cannot see in a single entry and returns an [*Error] with every problem:
//
//   - each hex of the map belongs to exactly one province;
//   - no province has two owners and nations own only land. This covers all nations in the content,
//     so that a mistake shows in every match;
//   - each nation that takes part exists, is listed once and has a capital, because a nation
//     without provinces is out of the game;
//   - no minor nation has a seat.
func New(set *content.Set, nations []string) (*World, error) {
	w := &World{content: set}
	problems := &Error{}
	w.addProvinces(problems)
	w.addNations(nations, problems)
	if problems.Total > 0 {
		return nil, problems
	}
	return w, nil
}

func (w *World) addProvinces(problems *Error) {
	var provinces []Province
	var towns []Town
	for key, p := range w.content.Map.All() {
		// Too many provinces for the ID type cannot fit on the map either, so some overlap and the
		// result is discarded.
		id := ProvinceID(len(provinces) + 1) //nolint:gosec // See above.
		province := Province{ID: id, Key: key, Sea: p.Type == content.ProvinceSea}
		if !province.Sea {
			province.Town = TownID(len(towns) + 1) //nolint:gosec // Far fewer than 2^32 fit in memory.
			towns = append(towns, Town{
				ID: province.Town, Province: id, Hex: Hex{col: int(p.Town.Col), row: int(p.Town.Row)},
			})
		}
		provinces = append(provinces, province)
		for _, run := range p.Tiles {
			w.addTiles(provinces, run, problems)
		}
	}
	for row := range Height {
		for _, s := range w.stretches(row, 0, Width) {
			if s.province == 0 {
				problems.report("%v: in no province", s)
			}
		}
	}
	w.provinces = newTable(provinces)
	w.towns = newTable(towns)
}

// addTiles gives a run of tiles to the last of the provinces.
func (w *World) addTiles(provinces []Province, run content.TileRun, problems *Error) {
	row, col := int(run.Row), int(run.Col)
	owner := provinces[len(provinces)-1]
	for _, s := range w.stretches(row, col, col+len(run.Terrain)) {
		if s.province != 0 {
			problems.report("%v: in province %q and again in %q", s, provinces[s.province-1].Key, owner.Key)
		}
	}
	for i := range len(run.Terrain) {
		terrain := ParseTerrain(run.Terrain[i])
		if terrain == UnknownTerrain {
			problems.report("row %d, column %d: unknown terrain letter %q", row, col+i, run.Terrain[i])
		}
		w.tiles[row*Width+col+i] = Tile{Terrain: terrain, Province: owner.ID}
	}
}

// stretch is a row of neighbouring tiles in one province, or in none.
type stretch struct {
	row, first, last int
	province         ProvinceID
}

func (s stretch) String() string {
	return fmt.Sprintf("row %d, columns %d to %d", s.row, s.first, s.last)
}

// stretches splits the columns from start up to but not including end by province.
func (w *World) stretches(row, start, end int) []stretch {
	var list []stretch
	for col := start; col < end; {
		s := stretch{row: row, first: col, province: w.tiles[row*Width+col].Province}
		for col < end && w.tiles[row*Width+col].Province == s.province {
			col++
		}
		s.last = col - 1
		list = append(list, s)
	}
	return list
}

func (w *World) addNations(keys []string, problems *Error) {
	for i, key := range keys {
		if n, ok := w.content.Nations.Get(key); !ok {
			problems.report("nation %q is not in the content", key)
		} else if n.Minor {
			problems.report("nation %q is a minor one, which nobody can play", key)
		} else if slices.Contains(keys[:i], key) {
			problems.report("nation %q takes part more than once", key)
		}
	}

	provinceIDs := make(map[string]ProvinceID, len(w.provinces.rows)) // For lookup only.
	for _, p := range w.provinces.rows {
		provinceIDs[p.Key] = p.ID
	}
	owners := make([]string, len(w.provinces.rows)+1) // By province ID, including absent nations.
	var nations []Nation
	add := func(key string, n content.Nation, takesPart bool) {
		var id NationID
		if takesPart {
			id = NationID(len(nations) + 1) //nolint:gosec // Far fewer than 2^32 fit in memory.
			nations = append(nations, Nation{ID: id, Key: key, Capital: provinceIDs[string(n.Capital)], Minor: n.Minor})
			if n.Capital == "" {
				problems.report("nation %q takes part but has no capital", key)
			}
		}
		for _, ref := range n.Provinces {
			province := &w.provinces.rows[provinceIDs[string(ref)]-1]
			if province.Sea {
				problems.report("nation %q owns %q, which is a sea zone", key, ref)
			}
			if first := owners[province.ID]; first != "" {
				problems.report("province %q belongs to nation %q and again to %q", ref, first, key)
			}
			owners[province.ID] = key
			province.Owner = id
		}
	}
	for key, n := range w.content.Playable() {
		add(key, n, slices.Contains(keys, key))
	}
	for key, n := range w.content.Nations.All() {
		if n.Minor {
			add(key, n, true)
		}
	}
	w.nations = newTable(nations)
}
