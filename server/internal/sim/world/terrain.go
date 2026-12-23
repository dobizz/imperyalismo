package world

import (
	"fmt"
	"strings"
)

// Terrain is what covers a tile. The names match those in docs/design/gameplay.md.
type Terrain uint8

// The kinds of terrain. UnknownTerrain is never on the map: it stands for terrain that a nation has
// not seen. Snapshots hold these numbers, so add new terrain at the end.
const (
	UnknownTerrain Terrain = iota
	Plains
	Farmland
	Forest
	Jungle
	Hills
	Mountains
	Desert
	Tundra
	Swamp
	Coast // Shallow sea next to land.
	Ocean

	// TerrainCount is the number of values above, for tables indexed by Terrain.
	TerrainCount = iota
)

var terrainNames = [TerrainCount]string{
	"unknown", "plains", "farmland", "forest", "jungle", "hills", "mountains", "desert", "tundra",
	"swamp", "coast", "ocean",
}

// String returns the name in lowercase.
func (t Terrain) String() string {
	if int(t) >= len(terrainNames) {
		return fmt.Sprintf("Terrain(%d)", uint8(t))
	}
	return terrainNames[t]
}

// IsSea reports whether the terrain is water.
func (t Terrain) IsSea() bool { return t == Coast || t == Ocean }

// terrainLetters holds the letter of each terrain in map files, in the order of the constants.
const terrainLetters = "?pafjhmdtsco"

// ParseTerrain returns the terrain for a letter of the map files, or UnknownTerrain if there is none.
func ParseTerrain(letter byte) Terrain {
	return Terrain(max(0, strings.IndexByte(terrainLetters, letter))) //nolint:gosec // At most 11.
}
