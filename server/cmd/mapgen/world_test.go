package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// testLayers returns layers that are water everywhere but on the given hexes, with a warm wet climate.
func testLayers(land ...hex) *layers {
	l := &layers{}
	for _, f := range []struct {
		data *[]byte
		fill byte
	}{{&l.land, '0'}, {&l.climate, '1'}, {&l.relief, '0'}, {&l.crop, '0'}, {&l.feature, none}} {
		*f.data = bytes.Repeat([]byte{f.fill}, width*height)
	}
	for _, h := range land {
		l.land[h] = 'a'
	}
	return l
}

// block returns the hexes of a rectangle.
func block(row, col, rows, cols int) []hex {
	var out []hex
	for r := range rows {
		for c := range cols {
			out = append(out, at(row+r, col+c))
		}
	}
	return out
}

func townOn(key string, h hex) town {
	return town{key: key, name: key + " town", province: key, culture: "test", at: h.center(), sources: []string{"S"}}
}

func seaOn(key string, h hex) sea {
	return sea{key: key, name: key, at: h.center(), sources: []string{"S"}}
}

var ocean = []sea{seaOn("ocean", at(100, 100))}

func wantError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one with %q", parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err, part)
		}
	}
}

func TestLandTerrain(t *testing.T) {
	for _, tt := range []struct {
		name                         string
		climate, relief, crop, extra byte
		want                         byte
	}{
		{"high relief beats all", 't', 'g', 'z', featureWet, 'm'},
		{"tundra", 't', '8', '0', none, 't'},
		{"ice", 'u', '0', '0', none, 't'},
		{"farmland beats hills", 'e', '7', '8', none, 'a'},
		{"too few fields", 'e', '0', '7', none, 'f'},
		{"oasis", '4', '0', '2', none, 'a'},
		{"no oasis in a cold desert", '5', '0', '2', none, 'd'},
		{"fields in a delta", '2', '0', '8', featureWet, 'a'},
		{"swamp", '2', '0', '0', featureWet, 's'},
		{"hills", '4', '7', '0', none, 'h'},
		{"desert", '4', '6', '0', none, 'd'},
		{"named grassland", 'e', '0', '0', featureGrass, 'p'},
		{"savanna", '3', '0', '0', none, 'p'},
		{"steppe", '7', '0', '0', none, 'p'},
		{"rainforest", '1', '0', '0', none, 'j'},
		{"monsoon", '2', '0', '0', none, 'j'},
		{"taiga", 'r', '0', '0', none, 'f'},
	} {
		h := at(50, 50)
		l := testLayers(h)
		l.climate[h], l.relief[h], l.crop[h], l.feature[h] = tt.climate, tt.relief, tt.crop, tt.extra
		if got := l.landTerrain(h); got != tt.want {
			t.Errorf("%s: got %c, want %c", tt.name, got, tt.want)
		}
	}
}

func TestClimateNear(t *testing.T) {
	l := testLayers()
	l.climate = bytes.Repeat([]byte{none}, width*height)
	if got := l.climateNear(at(5, 5)); got != none {
		t.Errorf("got %c from an empty layer", got)
	}
	l.climate[at(5, 8)], l.climate[at(5, 0)] = '4', '5'
	if got := l.climateNear(at(5, 5)); got != '4' {
		t.Errorf("got %c, want the nearest", got)
	}
}

func TestMakeTerrain(t *testing.T) {
	land := block(10, 10, 5, 5)
	l := testLayers(land...)
	pond, lake, half := at(12, 12), at(20, 20), at(10, 10)
	l.land[pond] = '0'
	l.land[half] = '5'
	l.land[at(10, 11)] = '4'
	l.land[lake], l.feature[lake] = 'a', featureLake
	overrides := map[hex]override{
		at(30, 30): {name: "island", terrain: makeLand},
		at(14, 14): {name: "strait", terrain: water},
		at(13, 11): {name: "marsh", terrain: 's'},
	}
	terrain, notes, err := makeTerrain(l, overrides, ocean)
	if err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		h    hex
		want byte
	}{
		"pond": {pond, 'j'}, "lake": {lake, 'o'}, "half land": {half, 'j'}, "less than half": {at(10, 11), 'c'},
		"island": {at(30, 30), 'j'}, "strait": {at(14, 14), 'c'}, "marsh": {at(13, 11), 's'},
		"coast": {at(30, 31), 'c'}, "open sea": {at(40, 40), 'o'},
	} {
		if got := terrain[tt.h]; got != tt.want {
			t.Errorf("%s: got %c, want %c", name, got, tt.want)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "Filled 1 hexes") {
		t.Errorf("notes are %q", notes)
	}
}

func TestMakeTerrainErrors(t *testing.T) {
	land := block(10, 10, 8, 8)
	l := testLayers(land...)
	_, _, err := makeTerrain(l, nil, []sea{seaOn("dry", at(12, 12))})
	wantError(t, err, "sea dry does not start on water")

	_, _, err = makeTerrain(l, map[hex]override{at(12, 12): {name: "strait", terrain: water}}, ocean)
	wantError(t, err, "strait")

	for _, h := range block(12, 12, 4, 4) {
		l.land[h] = '0'
	}
	_, _, err = makeTerrain(l, nil, ocean)
	wantError(t, err, "16 hexes of water", "seas.csv")
}

func build(t *testing.T, l *layers, towns []town, seas []sea) *world {
	t.Helper()
	w, err := newWorld(l, nil, towns, seas)
	if err != nil {
		t.Fatal(err)
	}
	if problems := check(w.provinces()); len(problems) > 0 {
		t.Fatal(problems)
	}
	return w
}

func TestProvincesGrow(t *testing.T) {
	// One landmass of 11 x 3, an island near the eastern town, and one that is as far from both. The
	// middle column would go to the western town, but mountains on that side slow it down.
	land := block(10, 0, 3, 11)
	island, middle := at(11, 14), at(40, 5)
	l := testLayers(append(slices.Clone(land), island, middle)...)
	for r := range 3 {
		l.relief[at(10+r, 3)] = 'z'
	}
	w := build(t, l, []town{townOn("a", at(11, 0)), townOn("b", at(11, 10))}, ocean)
	if w.owner[at(11, 4)] != 0 || w.owner[at(11, 5)] != 1 {
		t.Errorf("the border is not at the mountains: %v", w.owner[at(11, 0):at(11, 11)])
	}
	if w.owner[island] != 1 {
		t.Error("the island is not with the nearest town")
	}
	if distance(middle, w.townAt[0]) != distance(middle, w.townAt[1]) || w.owner[middle] != 0 {
		t.Error("a tie does not go to the first key")
	}
}

func TestSeaZones(t *testing.T) {
	l := testLayers(block(75, 0, 3, 3)...)
	w := build(t, l, []town{townOn("a", at(76, 1))}, []sea{seaOn("east", at(76, 10)), seaOn("west", at(76, 350))})
	if w.owner[at(76, 20)] != 0 || w.owner[at(76, 355)] != 1 || w.owner[at(76, 340)] != 1 {
		t.Error("the sea zones are not next to their points")
	}
	_, err := newWorld(l, nil, w.towns, []sea{seaOn("one", at(9, 9)), seaOn("two", at(9, 9))})
	wantError(t, err, "one", "two", "same hex")
	_, err = newWorld(l, nil, w.towns, nil)
	wantError(t, err, "no sea zone")
}

func TestPlaceTowns(t *testing.T) {
	land := block(50, 50, 2, 2)
	towns := []town{townOn("a", at(50, 49)), townOn("b", at(50, 50))}
	w := build(t, testLayers(land...), towns, ocean)
	if w.townAt[1] != at(50, 50) {
		t.Error("a town on land moved")
	}
	if w.townAt[0] != at(51, 50) {
		t.Errorf("the town on water is on %v, want the nearest free land", w.townAt[0].center())
	}
	if len(w.notes) != 1 || !strings.Contains(w.notes[0], "Moved town a") {
		t.Errorf("notes are %q", w.notes)
	}

	far := townOn("far", at(50, 60))
	outside := town{key: "outside", at: point{0, 85 * degree}}
	_, err := newWorld(testLayers(land...), nil, []town{far, outside, townOn("x", at(50, 50)), townOn("y", at(50, 50))}, ocean)
	wantError(t, err, "town far at", "town outside is outside the map", "towns x and y are both on row 50, column 50")
}

func TestLandCost(t *testing.T) {
	for _, letter := range []byte("pafjhmdts") {
		if landCost(letter) <= 0 || seaCost(letter) != 0 {
			t.Errorf("%c cannot be entered, or can by sea", letter)
		}
	}
	for _, letter := range []byte("co") {
		if landCost(letter) != 0 || seaCost(letter) != 1 {
			t.Errorf("%c can be entered by land, or not by sea", letter)
		}
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	towns := []town{townOn("a", at(0, 359)), townOn("b", at(1, 5))}
	towns[0].province = `Tricky: "Name" \ #1 <é>`
	towns[0].sources = []string{"One, 'x' (y, 1500), page 1", "- two: 3"}
	towns[1].circa = true
	provinces := build(t, testLayers(at(0, 358), at(0, 359), at(0, 0), at(1, 5)), towns, ocean).provinces()
	text := encode(provinces)
	set, err := content.Load(fstest.MapFS{"map/all.yaml": &fstest.MapFile{Data: text}})
	if err != nil {
		t.Fatal(err)
	}
	if got := listOf(set); !reflect.DeepEqual(got, provinces) {
		t.Errorf("got  %+v\nwant %+v", got[:2], provinces[:2])
	}
	if runs := provinces[0].Tiles; len(runs) != 2 || runs[0].Terrain != "j" || runs[1].Terrain != "jj" {
		t.Errorf("land across the seam is %+v", runs)
	}
}

func TestCheckFindsProblems(t *testing.T) {
	l := testLayers(append(block(50, 50, 1, 6), at(60, 60))...)
	good := build(t, l, []town{townOn("a", at(50, 50)), townOn("b", at(50, 55))}, ocean).provinces()
	for name, tt := range map[string]struct {
		change func(p []content.Province)
		want   string
	}{
		"gap":      {func(p []content.Province) { p[0].Tiles = p[0].Tiles[1:] }, "is in no province"},
		"overlap":  {func(p []content.Province) { p[1].Tiles = append(p[1].Tiles, p[0].Tiles[0]) }, "is in both"},
		"outside":  {func(p []content.Province) { p[0].Tiles[0].Row = -1 }, "outside the map"},
		"no town":  {func(p []content.Province) { p[0].Town.Row = height }, "town of a is outside"},
		"far town": {func(p []content.Province) { p[0].Town = p[1].Town }, "same hex"},
		"at sea":   {func(p []content.Province) { p[0].Town.Row = 0 }, "town of a is not on land"},
		"split": {func(p []content.Province) {
			p[0].Tiles[0] = content.TileRun{Row: 50, Col: 50, Terrain: "j"}
			p[0].Tiles = append(p[0].Tiles, content.TileRun{Row: 50, Col: 52, Terrain: "j"})
			p[1].Tiles = append(p[1].Tiles, content.TileRun{Row: 50, Col: 51, Terrain: "j"})
		}, "province a is not connected"},
		"coast": {func(p []content.Province) { p[2].Tiles[0].Terrain = "c" + p[2].Tiles[0].Terrain[1:] }, "water is coast"},
		"sea": {func(p []content.Province) {
			// Give the first row to a second zone, except for one hex.
			first := p[2].Tiles[0]
			p[2].Tiles[0] = content.TileRun{Row: 0, Col: 0, Terrain: "o"}
			second := p[2].Tiles[1]
			p[2].Tiles[1] = content.TileRun{Row: 2, Col: 0, Terrain: p[2].Tiles[2].Terrain}
			p[2].Tiles = append(p[2].Tiles[:2], p[2].Tiles[3:]...)
			p[1].Tiles = append(p[1].Tiles, second, content.TileRun{Row: 0, Col: 1, Terrain: first.Terrain[1:]})
		}, "sea zone ocean is not connected"},
	} {
		p := slices.Clone(good)
		for i := range p {
			p[i].Tiles = slices.Clone(p[i].Tiles)
		}
		tt.change(p)
		found := false
		var all []string
		for _, problem := range check(p) {
			found = found || strings.Contains(problem.Error(), tt.want)
			all = append(all, problem.Error())
		}
		if !found {
			t.Errorf("%s: %.300q does not contain %q", name, all, tt.want)
		}
	}
}

// writeInput writes a small but complete data directory.
func writeInput(t *testing.T, towns, seas, overrides string) string {
	t.Helper()
	dir := t.TempDir()
	if err := testLayers(block(50, 50, 4, 4)...).write(dir); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"towns.csv":     "key,name,province_name,culture,lon,lat,sources,circa\n" + towns,
		"seas.csv":      "key,name,lon,lat,sources\n" + seas,
		"overrides.csv": "name,lon,lat,terrain,reason,sources\n" + overrides,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const (
	goodTown     = "a,\"Old, (New)\",A,x,-117,31.5,One | Two,true\n" // row 51, column 51
	goodSea      = "o,Ocean,0,0,S\n"
	goodOverride = "Island,10,10,land,Small,S\n"
)

func TestRun(t *testing.T) {
	data, out := writeInput(t, goodTown, goodSea, goodOverride), t.TempDir()
	image := filepath.Join(out, "map.png")
	var log bytes.Buffer
	args := []string{"-data", data, "-out", out, "-png", image}
	if err := run(context.Background(), args, &log, nil); err != nil {
		t.Fatal(err)
	}
	if want := "Wrote 1 land provinces (17 hexes) and 1 sea zones (53983 hexes)"; !strings.Contains(log.String(), want) {
		t.Errorf("log %q does not contain %q", log.String(), want)
	}
	picture, err := os.ReadFile(image) //nolint:gosec // In a temporary directory.
	if err != nil || !bytes.HasPrefix(picture, []byte("\x89PNG")) {
		t.Errorf("no picture: %v", err)
	}
	text, err := os.ReadFile(filepath.Join(out, "land.yaml")) //nolint:gosec // In a temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Old, (New)"`, "- \"One\"\n    - \"Two\"\n  circa: true"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("land.yaml does not contain %q", want)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRunErrors(t *testing.T) {
	good, out := writeInput(t, goodTown, goodSea, ""), t.TempDir()
	ctx := context.Background()
	if err := run(ctx, []string{"-h"}, io.Discard, nil); err != nil {
		t.Errorf("asking for help gives %v", err)
	}
	for name, args := range map[string][]string{
		"unknown flag":   {"-x"},
		"extra argument": {"foo"},
		"no data":        {"-data", t.TempDir()},
		"no target":      {"-data", good, "-out", filepath.Join(out, "missing")},
		"no picture":     {"-data", good, "-out", out, "-png", filepath.Join(out, "missing", "x.png")},
		"bad table":      {"-data", writeInput(t, "", goodSea, ""), "-out", out},
		"dry sea":        {"-data", writeInput(t, goodTown, "o,O,-117,31.5,S\n", ""), "-out", out},
	} {
		if err := run(ctx, args, io.Discard, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if err := run(ctx, []string{"-data", good, "-out", out}, brokenWriter{}, nil); err == nil {
		t.Error("no error for a broken output")
	}
}

func TestTableErrors(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		towns, seas, overrides string
		want                   []string
	}{
		{
			"towns", goodTown + goodTown + "b,,B,x,200,ten, | S,yes\n", goodSea, "",
			[]string{
				`towns.csv:3: key "a" is used twice`, "towns.csv:4: name must not be empty", "lon must be a number",
				"lat must be a number", "empty source", "circa must be true or empty",
			},
		},
		{"no towns", "", goodSea, "", []string{"towns.csv has no towns"}},
		{"columns", "a,b\n", goodSea, "", []string{"towns.csv", "wrong number of fields"}},
		{"seas", goodTown, goodSea + goodSea, "", []string{`seas.csv:3: key "o" is used twice`}},
		{
			"overrides", goodTown, goodSea, goodOverride + "Other,10,10,lava,,S\nPole,0,89,land,x,S\n",
			[]string{"unknown terrain \"lava\"", "reason must not be empty", "same hex as Island", "Pole is outside the map"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := buildWorld(writeInput(t, tt.towns, tt.seas, tt.overrides))
			wantError(t, err, tt.want...)
		})
	}

	dir := t.TempDir()
	_, err := readTowns(dir)
	wantError(t, err, "read table")
	for text, want := range map[string]string{"": "read header", "a,b\n": "the columns are"} {
		if err := os.WriteFile(filepath.Join(dir, "towns.csv"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := readTowns(dir)
		wantError(t, err, want)
	}
}
