package military

import (
	"encoding/json"
	"flag"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The client shows a way before it orders it, with a search of its own. This file and
// web/src/game/path.test.ts check both against the same cases. After a change to the search or to the costs,
// run this test with -update-paths.

var updatePaths = flag.Bool("update-paths", false, "write the shared path cases again")

const pathCasesFile = "../../../../web/src/game/pathCases.json"

type pathCases struct {
	// LandCosts and SeaCosts are as in the catalogue.
	LandCosts []uint16   `json:"land_costs"`
	SeaCosts  []uint16   `json:"sea_costs"`
	Cases     []pathCase `json:"cases"`
}

type pathCase struct {
	Sea  bool `json:"sea"`
	From int  `json:"from"`
	To   int  `json:"to"`
	// Fill is the terrain of all hexes but those in Hexes, which holds pairs of index and terrain.
	Fill  world.Terrain `json:"fill"`
	Hexes [][2]int      `json:"hexes"`
	// Path is null if there is none.
	Path []int `json:"path"`
}

func hexAtIndex(t *testing.T, i int) world.Hex {
	t.Helper()
	h, err := world.HexAt(i%world.Width, i/world.Width)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func indexOfHex(h world.Hex) int { return h.Row()*world.Width + h.Col() }

// makePathCases returns small random maps around places all over the world, also at its edges.
func makePathCases(t *testing.T) []pathCase {
	t.Helper()
	random := rand.New(rand.NewPCG(3, 14)) //nolint:gosec // The same cases every time.
	var cases []pathCase
	for n := range 60 {
		c := pathCase{Sea: n%4 == 3, Hexes: [][2]int{}}
		col, row := random.IntN(world.Width), random.IntN(world.Height)
		switch n % 5 {
		case 1:
			col = 0 // The seam.
		case 2:
			row = 0
		case 3:
			row = world.Height - 1
		}
		middle := hexAtIndex(t, row*world.Width+col)
		around := middle.Range(3 + random.IntN(4))
		// Half of the maps are in the unknown, and the others are closed in, so that there may be no way.
		closed := world.Ocean
		if c.Sea {
			closed = world.Plains
		}
		if n%2 == 1 {
			c.Fill = closed
		}
		for _, h := range around {
			var terrain world.Terrain
			switch {
			case c.Sea:
				terrain = []world.Terrain{world.Coast, world.Ocean, world.Plains, world.UnknownTerrain}[random.IntN(4)]
			default:
				terrain = world.Terrain(random.IntN(world.TerrainCount)) //nolint:gosec // Small.
			}
			c.Hexes = append(c.Hexes, [2]int{indexOfHex(h), int(terrain)})
		}
		c.From = indexOfHex(around[random.IntN(len(around))])
		c.To = indexOfHex(around[random.IntN(len(around))])
		cases = append(cases, c)
	}
	return cases
}

func TestPathCases(t *testing.T) {
	t.Parallel()
	land, sea, err := TerrainCosts(realContent())
	if err != nil {
		t.Fatal(err)
	}
	cases := makePathCases(t)
	var finder world.Pathfinder
	found := 0
	for i := range cases {
		c := &cases[i]
		terrain := map[int]world.Terrain{}
		for _, h := range c.Hexes {
			terrain[h[0]] = world.Terrain(h[1]) //nolint:gosec // Below TerrainCount.
		}
		costs := &land
		if c.Sea {
			costs = &sea
		}
		path, err := finder.Find(hexAtIndex(t, c.From), hexAtIndex(t, c.To), func(h world.Hex) (world.Terrain, bool) {
			if known, ok := terrain[indexOfHex(h)]; ok {
				return known, true
			}
			return c.Fill, true
		}, costs)
		if err == nil {
			found++
			for _, h := range path.Hexes {
				c.Path = append(c.Path, indexOfHex(h))
			}
		}
	}
	if found < len(cases)/3 || found == len(cases) {
		t.Errorf("%d of %d cases have a way, so they test little", found, len(cases))
	}
	want := pathCases{LandCosts: land[:], SeaCosts: sea[:], Cases: cases}
	if *updatePaths {
		data, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pathCasesFile, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(pathCasesFile)
	if err != nil {
		t.Fatal(err)
	}
	var got pathCases
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.LandCosts, want.LandCosts) || !slices.Equal(got.SeaCosts, want.SeaCosts) ||
		!reflect.DeepEqual(got.Cases, want.Cases) {
		t.Errorf("%s is out of date", pathCasesFile)
	}
}
