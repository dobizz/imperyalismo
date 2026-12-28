// Package worldtest provides a small invented world that covers the whole map, for tests.
//
// It has no real geography, names or sources. It does have what tests tend to need: 16 nations, every
// kind of terrain, land and sea on both sides of the seam, provinces that cross it, islands, and
// polar land that can be walked all the way round.
package worldtest

import (
	"bytes"
	"fmt"
	"sync"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// UnitType is the key of the only unit type.
const UnitType = "test_unit"

// Names of the files that hold provinces and nations.
const (
	MapFile    = "map/test.yaml"
	NationFile = "nations/test.yaml"
)

// blocks draws the map. Each character is one province of 20 columns by 15 rows: a letter for land of
// that nation, # for land that nobody owns, and ~ for sea. The map is shifted 10 columns west, so the
// first province of each row crosses the seam, and each town is at column 20 × its place in the row.
var blocks = [...]string{
	"~~~~~~~~~~~~~~~~~~",
	"BB~~CCDD~~EEFF~~AA",
	"BB#~CCDD#~EEFF#~AA",
	"G##~#HH##~~II##~GG",
	"GG~~~HH~~~~II~~~#G",
	"~~~~~~~~~~~~~~~~~~",
	"JJ~~KKLL~~MM~~~~NN",
	"JJ#~KKLL#~MM#~~~NN",
	"~~~~O~~~~~~PP~~~~~",
	"##################",
}

const (
	blockWidth  = world.Width / len("~~~~~~~~~~~~~~~~~~")
	blockHeight = world.Height / len(blocks)
	landLetters = "pafjhmdts"
)

// Nations returns the keys of all nations in ascending order: nation_a to nation_p.
func Nations() []string {
	var keys []string
	for letter := 'a'; letter <= 'p'; letter++ {
		keys = append(keys, fmt.Sprintf("nation_%c", letter))
	}
	return keys
}

// ProvinceKey returns the key of the province at a hex, such as province_3_0.
func ProvinceKey(h world.Hex) string {
	row, col := blockAt(h)
	return fmt.Sprintf("province_%d_%d", row, col)
}

// Content returns the content of the test world. Everyone shares it, so it must not be modified.
var Content = sync.OnceValue(func() *content.Set { return must(content.Load(Files())) })

// New returns a new test world in which all nations take part. It has no units.
func New() *world.World { return must(world.New(Content(), Nations())) }

// Files returns the content files of the test world. The caller may change them, for example to
// break something, and pass them to [content.Load].
func Files() fstest.MapFS {
	return fstest.MapFS{
		MapFile:           {Data: mapFile()},
		NationFile:        {Data: nationFile()},
		"units/test.yaml": {Data: []byte("- {key: " + UnitType + ", name: Test Unit}\n")},
	}
}

func mapFile() []byte {
	var b bytes.Buffer
	for row, line := range blocks {
		for col := range line {
			town := must(world.HexAt(col*blockWidth, row*blockHeight+blockHeight/2))
			fmt.Fprintf(&b, "- key: %s\n  name: Test Province %d %d\n", ProvinceKey(town), row, col)
			b.WriteString("  sources: [\"Test fixture, not a real source\"]\n")
			if isLand(town) {
				fmt.Fprintf(&b, "  type: land\n  culture: test\n  town: {name: Test Town %d %d, row: %d, col: %d}\n",
					row, col, town.Row(), town.Col())
			} else {
				b.WriteString("  type: sea\n")
			}
			b.WriteString("  tiles:\n")
			for tileRow := row * blockHeight; tileRow < (row+1)*blockHeight; tileRow++ {
				west := col*blockWidth - blockWidth/2
				if west < 0 { // The content format splits a run at the seam.
					writeRun(&b, tileRow, west+world.Width, world.Width)
					west = 0
				}
				writeRun(&b, tileRow, west, col*blockWidth+blockWidth/2)
			}
		}
	}
	return b.Bytes()
}

func writeRun(b *bytes.Buffer, row, start, end int) {
	fmt.Fprintf(b, "    - {row: %d, col: %d, terrain: ", row, start)
	for col := start; col < end; col++ {
		b.WriteByte(terrainLetter(must(world.HexAt(col, row))))
	}
	b.WriteString("}\n")
}

func terrainLetter(h world.Hex) byte {
	if isLand(h) {
		return landLetters[(h.Row()/2*4+h.Col()/3)%len(landLetters)]
	}
	for _, n := range h.Neighbours() {
		if isLand(n) {
			return 'c'
		}
	}
	return 'o'
}

func nationFile() []byte {
	var b bytes.Buffer
	for i, key := range Nations() {
		var provinces []string
		for row, line := range blocks {
			for col := range line {
				if int(line[col]) == 'A'+i {
					provinces = append(provinces, fmt.Sprintf("province_%d_%d", row, col))
				}
			}
		}
		fmt.Fprintf(&b, "- key: %s\n  name: Test Nation %c\n", key, 'A'+i)
		b.WriteString("  culture: test\n  sources: [\"Test fixture, not a real source\"]\n")
		b.WriteString("  leaning: {kind: trade, reason: Test fixture, sources: [\"Test fixture, not a real source\"]}\n")
		fmt.Fprintf(&b, "  capital: %s\n  provinces:\n", provinces[0])
		for _, p := range provinces {
			fmt.Fprintf(&b, "    - %s\n", p)
		}
	}
	return b.Bytes()
}

func isLand(h world.Hex) bool {
	row, col := blockAt(h)
	return blocks[row][col] != '~'
}

func blockAt(h world.Hex) (row, col int) {
	return h.Row() / blockHeight, (h.Col() + blockWidth/2) % world.Width / blockWidth
}

// must is for values that depend only on this file, so an error is a mistake in it.
func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
