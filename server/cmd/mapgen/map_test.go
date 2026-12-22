package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	simworld "github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	committedMap  = "../../../content/map"
	committedData = "data"
)

// listOf returns the provinces of a content set in order of their keys.
func listOf(set *content.Set) []content.Province {
	out := make([]content.Province, 0, set.Map.Len())
	for _, p := range set.Map.All() {
		out = append(out, p)
	}
	return out
}

// loadContent returns the real content of the game.
func loadContent(t *testing.T) *content.Set {
	t.Helper()
	root, err := os.OpenRoot("../../../content")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	set, err := content.Load(root.FS())
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// loadMap returns the committed provinces and the terrain of each hex.
func loadMap(t *testing.T) ([]content.Province, []byte) {
	t.Helper()
	provinces := listOf(loadContent(t))
	terrain := make([]byte, width*height)
	for _, p := range provinces {
		for _, run := range p.Tiles {
			copy(terrain[int(run.Row)*width+int(run.Col):], run.Terrain)
		}
	}
	return provinces, terrain
}

func TestCommittedMapIsValid(t *testing.T) {
	provinces, _ := loadMap(t)
	for _, problem := range check(provinces) {
		t.Error(problem)
	}
}

// A match can start on the committed map: every hex has a province and every town stands on land.
func TestCommittedMapFormsAWorld(t *testing.T) {
	set := loadContent(t)
	w, err := simworld.New(set, nil)
	if err != nil {
		t.Fatal(err)
	}
	towns, err := readTowns(committedData)
	if err != nil {
		t.Fatal(err)
	}
	placed := 0
	for town := range w.Towns() {
		placed++
		tile := w.Tile(town.Hex)
		if tile.Province != town.Province {
			t.Errorf("town %d stands in province %d, not in its own, %d", town.ID, tile.Province, town.Province)
		}
		if tile.Terrain == simworld.Coast || tile.Terrain == simworld.Ocean {
			t.Errorf("town %d stands on water", town.ID)
		}
	}
	if placed != len(towns) {
		t.Errorf("the world has %d towns, want the %d in towns.csv", placed, len(towns))
	}
}

func TestCommittedMapIsUpToDate(t *testing.T) {
	dir := t.TempDir()
	if err := generate(committedData, dir, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"land.yaml", "sea.yaml"} {
		got, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // In a temporary directory.
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(committedMap, name)) //nolint:gosec // A fixed directory.
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("content/map/%s is stale or differs on this platform: run make map", name)
		}
	}
}

func place(t *testing.T, lon, lat float64) hex {
	t.Helper()
	h, ok := hexAt(point{micro(lon), micro(lat)})
	if !ok {
		t.Fatalf("%v, %v is outside the map", lon, lat)
	}
	return h
}

func TestLandmarks(t *testing.T) {
	const anyLand, anySea = "pafjhmdts", "co"
	_, terrain := loadMap(t)
	for _, tt := range []struct {
		name     string
		lon, lat float64
		want     string
	}{
		{"Paris basin", 2.35, 48.86, "a"},
		{"Alps", 8.0, 46.5, "m"},
		{"Himalaya", 86.9, 27.9, "m"},
		{"Andes at Cusco", -72.0, -13.5, "m"},
		{"Sahara at Taoudenni", -4, 22.7, "d"},
		{"Rub al Khali", 50, 20, "d"},
		{"Gobi", 104, 42.5, "d"},
		{"Taklamakan", 82, 39, "d"},
		{"Central Australia", 130, -25, "d"},
		{"Amazon at Manaus", -62, -4, "j"},
		{"Congo Basin", 21, 0, "j"},
		{"Taymyr", 100, 74.5, "t"},
		{"Greenland ice", -40, 72, "t"},
		{"Great Plains", -100, 41, "p"},
		{"Pampas", -62, -36, "p"},
		{"Kazakh Steppe", 67, 49, "pa"},
		{"Ganges plain", 80, 27, "a"},
		{"North China Plain", 115, 35, "a"},
		{"Nile Delta", 31, 30.9, "a"},
		{"Central Siberia", 100, 62, "f"},
		{"Pantanal", -57, -18, "s"},
		{"Sudd", 30.5, 7.5, "s"},
		{"Everglades", -80.9, 26, "s"},
		{"Isthmus of Panama", -80.5, 8.9, anyLand},
		{"Sinai", 33.5, 30, anyLand},
		{"Malta", 14.4, 35.9, anyLand},
		{"Terceira, Azores", -27.2, 38.72, anyLand},
		{"Gran Canaria", -15.6, 27.95, anyLand},
		{"Ternate, Maluku", 127.35, 0.8, anyLand},
		{"Cebu, Visayas", 123.9, 10.3, anyLand},
		{"Hormuz", 56.46, 27.07, anyLand},
		{"Constantinople", 28.98, 41.01, anyLand},
		{"Copenhagen", 12.57, 55.68, anyLand},
		{"Tahiti", -149.45, -17.65, anyLand},
		{"Efate, Vanuatu", 168.35, -17.67, anyLand},
		{"Unalaska, Aleutians", -166.65, 53.67, anyLand},
		{"Strait of Gibraltar", -5.6, 35.95, "c"},
		{"Strait of Malacca", 101.6, 2.2, "c"},
		{"Bay of Bengal", 88, 14, "o"},
		{"Mid-Atlantic", -35, 30, "o"},
		{"Gulf of Mexico", -90, 25, "o"},
		{"Caspian Sea", 51, 41, anySea},
		{"Hudson Bay", -85, 59, "o"},
	} {
		if got := terrain[place(t, tt.lon, tt.lat)]; !strings.ContainsRune(tt.want, rune(got)) {
			t.Errorf("%s has terrain %c, want one of %q", tt.name, got, tt.want)
		}
	}
}

// steps returns the length of the shortest way between two hexes over water or over land, or -1.
func steps(terrain []byte, from, to hex, overWater bool) int {
	if isWater(terrain[from]) != overWater || isWater(terrain[to]) != overWater {
		return -1
	}
	far := map[hex]int{from: 0}
	for queue := []hex{from}; len(queue) > 0; queue = queue[1:] {
		if queue[0] == to {
			return far[to]
		}
		for _, n := range queue[0].neighbors() {
			if _, seen := far[n]; !seen && isWater(terrain[n]) == overWater {
				far[n] = far[queue[0]] + 1
				queue = append(queue, n)
			}
		}
	}
	return -1
}

func TestStraitsAndIsthmuses(t *testing.T) {
	_, terrain := loadMap(t)
	type end struct{ lon, lat float64 }
	for _, tt := range []struct {
		name     string
		from, to end
		water    bool
		most     int // 0 means that there must be no way at all
	}{
		{"Strait of Gibraltar", end{-8.5, 36}, end{-2, 36}, true, 8},
		{"Danish straits", end{10.5, 57.5}, end{16, 55.2}, true, 9},
		{"Dardanelles and Bosporus", end{24.8, 38.5}, end{30.5, 42}, true, 9},
		{"Bab-el-Mandeb", end{40, 17}, end{48, 12}, true, 13},
		{"Strait of Hormuz", end{52, 27}, end{60, 24.5}, true, 11},
		{"Strait of Malacca", end{97, 5.5}, end{105, 3}, true, 13},
		{"Sunda Strait", end{103, -7}, end{108, -5}, true, 8},
		{"Strait of Messina", end{14.5, 39}, end{17, 37}, true, 5},
		{"Strait of Dover", end{-3, 50}, end{3, 53}, true, 10},
		{"Bering Strait", end{-172, 62}, end{-168.5, 68}, true, 9},
		{"White Sea", end{42, 69}, end{38, 65.5}, true, 8},
		{"Drake Passage", end{-60, -55}, end{-76, -54}, true, 19},
		{"Korea Strait", end{125, 32}, end{131, 37}, true, 12},
		{"Isthmus of Panama", end{-84, 10}, end{-76, 7}, false, 13},
		{"Isthmus of Kra", end{99, 13}, end{102, 4}, false, 13},
		{"Isthmus of Suez", end{31, 29}, end{36, 31}, false, 8},
		{"Caspian Sea is closed", end{51, 42}, end{34, 43.3}, true, 0},
		{"England is an island", end{-1, 52}, end{2, 48}, false, 0},
		{"Sumatra is an island", end{101, 0}, end{102, 4}, false, 0},
		{"Sicily is an island", end{14.2, 37.3}, end{16.5, 39.5}, false, 0},
		{"America is apart from Asia", end{-173, 66}, end{-164, 65}, false, 0},
	} {
		got := steps(terrain, place(t, tt.from.lon, tt.from.lat), place(t, tt.to.lon, tt.to.lat), tt.water)
		if tt.most == 0 && got != -1 || tt.most > 0 && (got < 0 || got > tt.most) {
			t.Errorf("%s: the way takes %d steps, want at most %d (0 means no way)", tt.name, got, tt.most)
		}
	}
}
