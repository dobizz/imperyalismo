package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func square(west, south, east, north float64) string {
	return fmt.Sprintf("[[%v,%v],[%v,%v],[%v,%v],[%v,%v],[%v,%v]]",
		west, south, east, south, east, north, west, north, west, south)
}

func TestRasterFill(t *testing.T) {
	features, err := parseGeoJSON([]byte(`{"features":[
		{"properties":{"NAME":"A","FEATURECLA":"Island"},"geometry":{"type":"Polygon","coordinates":[` +
		square(0, 0, 10, 9) + `,` + square(2, 3, 4, 6) + `]}},
		{"properties":{"name":"B"},"geometry":{"type":"MultiPolygon","coordinates":[[` +
		square(20, 80, 21, 77) + `],[` + square(-171, 0, -167, 0.9) + `]]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if features[0].name != "A" || features[0].class != "Island" || features[1].name != "B" {
		t.Errorf("wrong names: %+v", features)
	}
	cells := cover(features, func(f feature) bool { return f.name == "A" })
	total := 0
	for _, n := range cells {
		total += n
	}
	if want := 100*90 - 20*30; total != want {
		t.Errorf("a square with a hole covers %d cells, want %d", total, want)
	}
	if h := place(t, 1.5, 1.5); cells[h] != cellsInHex {
		t.Errorf("a hex inside has %d cells", cells[h])
	}
	if h := place(t, 3, 4.5); cells[h] != 0 {
		t.Errorf("a hex in the hole has %d cells", cells[h])
	}
	cells = cover(features, func(f feature) bool { return f.name == "B" })
	if west, east := cells[place(t, -170.5, 0.5)], cells[place(t, -168, 0.5)]; west < 45 || east < 45 {
		t.Errorf("an area across the seam covers %d and %d cells", west, east)
	}
	if cells[place(t, 20.5, 77.8)] != 90 {
		t.Error("an area across the northern edge is not drawn")
	}
}

func TestParseGeoJSONErrors(t *testing.T) {
	for _, text := range []string{
		"{", `{"features":[{"geometry":{"type":"Point","coordinates":[1,2]}}]}`,
		`{"features":[{"geometry":{"type":"Polygon","coordinates":"x"}}]}`,
	} {
		if _, err := parseGeoJSON([]byte(text)); err == nil {
			t.Errorf("no error for %s", text)
		}
	}
}

func TestDivision(t *testing.T) {
	for _, tt := range [][4]int64{{7, 2, 3, 4}, {-7, 2, -4, -3}, {6, 2, 3, 3}, {-6, 2, -3, -3}} {
		if f, c := floorDiv(tt[0], tt[1]), ceilDiv(tt[0], tt[1]); f != tt[2] || c != tt[3] {
			t.Errorf("%d/%d gives %d and %d", tt[0], tt[1], f, c)
		}
	}
}

// packLZW is a TIFF LZW encoder. It is slow but simple.
func packLZW(data []byte) []byte {
	var out []byte
	var buffer uint64
	var have int
	size := 0 // of the table after the current code
	emit := func(code int) {
		wide := 9
		for size >= 1<<wide-1 && wide < 12 {
			wide++
		}
		buffer = buffer<<wide | uint64(code) //nolint:gosec // Not negative.
		for have += wide; have >= 8; have -= 8 {
			out = append(out, byte(buffer>>(have-8))) //nolint:gosec // Only the low bits matter.
		}
	}
	table := map[string]int{}
	reset := func() {
		emit(256)
		clear(table)
		for i := range 256 {
			table[string([]byte{byte(i)})] = i
		}
		size = 257 // the first code after a reset adds no entry to the decoder's table
	}
	reset()
	next := 258
	piece := ""
	for _, b := range data {
		longer := piece + string([]byte{b})
		if _, ok := table[longer]; ok {
			piece = longer
			continue
		}
		emit(table[piece])
		table[longer] = next
		next++
		size++
		if next == 4094 {
			reset()
			next = 258
		}
		piece = string([]byte{b})
	}
	emit(table[piece])
	return append(out, byte(buffer<<(8-have)), 0) //nolint:gosec // Only the low bits matter.
}

func u32(n int) uint32 { return uint32(n) } //nolint:gosec // Test images are small.

type tag struct {
	id     uint16
	values []uint32
}

func tiffTags(wide, high, tile int, tiles []uint32, sizes []uint32) []tag {
	one := func(v int) []uint32 { return []uint32{u32(v)} }
	return []tag{
		{tagWidth, one(wide)},
		{tagHeight, one(high)},
		{tagBits, one(8)},
		{tagCompression, one(compressionLZW)},
		{tagTileWidth, one(tile)},
		{tagTileHeight, one(tile)},
		{tagTileOffsets, tiles},
		{tagTileSizes, sizes},
	}
}

// makeTIFF returns a tiled image with the given pixels.
func makeTIFF(pixels []byte, wide, high, tile int) []byte {
	out := []byte("II*\x00\x00\x00\x00\x00")
	var offsets, sizes []uint32
	seen := map[string][]byte{} // large images repeat few tiles, and packing is slow
	for top := 0; top < high; top += tile {
		for left := 0; left < wide; left += tile {
			block := make([]byte, tile*tile)
			for y := top; y < min(top+tile, high); y++ {
				copy(block[(y-top)*tile:(y-top+1)*tile], pixels[y*wide+left:(y+1)*wide])
			}
			packed, ok := seen[string(block)]
			if !ok {
				packed = packLZW(block)
				seen[string(block)] = packed
			}
			offsets = append(offsets, u32(len(out)))
			sizes = append(sizes, u32(len(packed)))
			out = append(out, packed...)
		}
	}
	return addTags(out, tiffTags(wide, high, tile, offsets, sizes))
}

func addTags(out []byte, tags []tag) []byte {
	order := binary.LittleEndian
	var entries []byte
	for _, t := range tags {
		entries = order.AppendUint16(entries, t.id)
		entries = order.AppendUint16(entries, 4)
		entries = order.AppendUint32(entries, u32(len(t.values)))
		if len(t.values) == 1 {
			entries = order.AppendUint32(entries, t.values[0])
			continue
		}
		entries = order.AppendUint32(entries, u32(len(out)))
		for _, v := range t.values {
			out = order.AppendUint32(out, v)
		}
	}
	// A 16 bit value, and a text that the reader must skip.
	entries = append(entries, 0x3d, 1, 3, 0, 1, 0, 0, 0, 1, 0, 0, 0)
	entries = append(entries, 0x81, 0x87, 2, 0, 1, 0, 0, 0, 'x', 0, 0, 0)
	order.PutUint32(out[4:], u32(len(out)))
	out = order.AppendUint16(out, uint16(u32(len(tags)+2)&0xffff))
	return append(out, entries...)
}

func TestDecodeTIFF(t *testing.T) {
	const wide, high = 300, 200
	pixels := make([]byte, wide*high)
	state := uint32(1)
	for i := range pixels {
		state = state*1103515245 + 12345
		pixels[i] = byte(state >> 16) //nolint:gosec // Only the low bits matter: noise fills the table; the rest makes long pieces
		if i%wide < 150 {
			pixels[i] = byte(i / wide / 60)
		}
	}
	got, w, h, err := decodeTIFF(makeTIFF(pixels, wide, high, 128))
	if err != nil {
		t.Fatal(err)
	}
	if w != wide || h != high || !bytes.Equal(got, pixels) {
		t.Error("the image changed")
	}
}

func TestDecodeTIFFErrors(t *testing.T) {
	head := []byte("II*\x00\x00\x00\x00\x00")
	good := makeTIFF(make([]byte, 16), 4, 4, 4)
	for name, data := range map[string][]byte{
		"empty":            nil,
		"wrong byte order": []byte("MM\x00*\x00\x00\x00\x00"),
		"no directory":     []byte("II*\x00\xff\x00\x00\x00"),
		"cut directory":    good[:len(good)-4],
		"no tags":          addTags(bytes.Clone(head), nil),
		"huge":             addTags(bytes.Clone(head), tiffTags(1<<20, 4, 4, []uint32{8}, []uint32{1})),
		"missing tile":     addTags(bytes.Clone(head), tiffTags(8, 4, 4, []uint32{8}, []uint32{1})),
		"tile past end":    addTags(bytes.Clone(head), tiffTags(4, 4, 4, []uint32{1 << 30}, []uint32{9})),
		"bad tile":         addTags(bytes.Clone(head), tiffTags(4, 4, 4, []uint32{8}, []uint32{1})),
	} {
		if _, _, _, err := decodeTIFF(data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for name, data := range map[string][]byte{
		"end code": {0x80, 0xc0, 0x40}, "code not in table": {0x80, 0x60, 0x00}, "nothing": nil,
	} {
		if _, err := unpackLZW(data, 4); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// cropBlock returns a compressed block in which every cell has the same value, padded to size.
func cropBlock(t *testing.T, value float32, size int) []byte {
	t.Helper()
	const count = hydeBlockX * hydeBlockY
	raw := make([]byte, 0, 4*count)
	for _, b := range binary.LittleEndian.AppendUint32(nil, math.Float32bits(value)) {
		raw = append(raw, bytes.Repeat([]byte{b}, count)...)
	}
	var out bytes.Buffer
	z := zlib.NewWriter(&out)
	if _, err := z.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return append(out.Bytes(), make([]byte, size-out.Len())...)
}

func TestDecodeCroplandErrors(t *testing.T) {
	if _, err := decodeCropland(nil, hydeBlocks); err == nil {
		t.Error("no error for missing data")
	}
	if _, err := decodeCropland(make([]byte, 100), [9]int{100}); err == nil {
		t.Error("no error for bad data")
	}
	var short bytes.Buffer
	z := zlib.NewWriter(&short)
	_ = z.Close()
	if _, err := unpackBlock(short.Bytes()); err == nil {
		t.Error("no error for a short block")
	}
}

// smallWorld returns stand-ins for the original files: one square of land from 0 to 20 degrees east
// and north, with a lake, a delta and a prairie in it.
func smallWorld(t *testing.T) map[string][]byte {
	t.Helper()
	area := func(name, class, coordinates string) string {
		return fmt.Sprintf(`{"properties":{"NAME":%q,"FEATURECLA":%q},"geometry":{"type":"Polygon","coordinates":[%s]}}`,
			name, class, coordinates)
	}
	collection := func(items ...string) []byte { return []byte(`{"features":[` + strings.Join(items, ",") + `]}`) }

	pixels := make([]byte, 3600*1800)
	for y := range 1800 {
		for x := range 3600 {
			pixels[y*3600+x] = byte(1 + y/900) // class 1 in the north, class 2 in the south
		}
	}
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, err := z.Create("1901_1930/koppen_geiger_0p1.tif")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(makeTIFF(pixels, 3600, 1800, 180)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	relief := make([]byte, 2*4320*2160)
	put := func(lon, lat int, meters uint16) {
		binary.BigEndian.PutUint16(relief[2*((90-lat)*12*4320+lon*12):], meters)
	}
	put(5, 5, 2000)
	put(8, 5, 0xff00) // 256 m below the sea
	var crops []byte
	for i, size := range hydeBlocks {
		crops = append(crops, cropBlock(t, []float32{-9999, 8.6}[i%2], size)...)
	}
	return map[string][]byte{
		landFile:  collection(area("", "Land", square(0, 0, 20, 20))),
		lakesFile: collection(area("Lake Victoria", "Lake", square(2, 2, 6, 6)), area("Pond", "Lake", square(9, 2, 12, 6))),
		regionsFile: collection(area("Delta", "Delta", square(10, 10, 14, 14)),
			area("PAMPAS", "Plain", square(15, 10, 19, 14))),
		climateFile: archive.Bytes(), reliefFile: relief, croplands: crops,
	}
}

func TestBuildLayersErrors(t *testing.T) {
	empty := []byte(`{"features":[]}`)
	files := map[string][]byte{}
	// Each file is wrong until the loop has passed it.
	for _, name := range []string{landFile, lakesFile, regionsFile, croplands} {
		_, err := buildLayers(files)
		wantError(t, err, name)
		files[name] = empty
	}
	if _, err := reliefLayer(nil); err == nil {
		t.Error("no error for missing relief")
	}
	if _, err := climateLayer([]byte("x")); err == nil {
		t.Error("no error for a bad archive")
	}
	if err := testLayers().write(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("no error for a missing directory")
	}
}

func TestClimateLayerErrors(t *testing.T) {
	archive := func(name string, data []byte) []byte {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	if _, err := climateLayer(archive("other", nil)); err == nil {
		t.Error("no error for a missing file")
	}
	if _, err := climateLayer(archive("1901_1930/koppen_geiger_0p1.tif", makeTIFF(make([]byte, 16), 4, 4, 4))); err == nil {
		t.Error("no error for the wrong size")
	}
}

func TestReadLayersErrors(t *testing.T) {
	if _, err := readLayers(t.TempDir()); err == nil {
		t.Error("no error for missing files")
	}
	for _, text := range []string{"0\n", strings.Repeat(strings.Repeat("!", width)+"\n", height)} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "land.txt"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readLayers(dir); err == nil {
			t.Error("no error for a bad layer")
		}
	}
}

func TestFetch(t *testing.T) {
	const text = "0123456789"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.ServeContent(w, r, "x", time.Time{}, strings.NewReader(text))
	}))
	defer server.Close()
	sum := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

	cache := filepath.Join(t.TempDir(), "cache")
	whole := download{name: "whole", url: server.URL, size: 10, whole: true, sha256: sum(text)}
	part := download{name: "part", url: server.URL, first: 3, size: 4, sha256: sum("3456")}
	for range 2 {
		for _, d := range []download{whole, part} {
			data, err := d.fetch(context.Background(), cache)
			if err != nil {
				t.Fatal(err)
			}
			if sum(string(data)) != d.sha256 {
				t.Errorf("%s is %q", d.name, data)
			}
		}
	}
	if requests != 2 {
		t.Errorf("%d requests, want 2: the cache was not used", requests)
	}
	if err := os.WriteFile(filepath.Join(cache, "whole"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := whole.fetch(context.Background(), cache); err != nil {
		t.Errorf("a damaged file is not fetched again: %v", err)
	}

	changed := whole
	changed.name, changed.sha256 = "changed", sum("other")
	noRange := part
	noRange.name, noRange.first = "range", 100
	badURL := whole
	badURL.name, badURL.url = "url", ":"
	gone := whole
	gone.name, gone.url = "gone", "http://127.0.0.1:0"
	for _, d := range []download{changed, noRange, badURL, gone} {
		if _, err := d.fetch(context.Background(), cache); err == nil {
			t.Errorf("%s: no error", d.name)
		}
	}
	if _, err := whole.fetch(context.Background(), filepath.Join(cache, "whole")); err == nil {
		t.Error("no error for a cache that is a file")
	}
}

func TestDownloadsArePinned(t *testing.T) {
	for _, d := range downloads {
		if len(d.sha256) != 64 || d.size <= 0 || !strings.HasPrefix(d.url, "https://") {
			t.Errorf("%s is not pinned", d.name)
		}
	}
	var total int64
	for _, size := range hydeBlocks {
		total += int64(size)
	}
	if last := downloads[len(downloads)-1]; last.name != croplands || last.size != total {
		t.Errorf("the blocks have %d bytes, the download %d", total, last.size)
	}
}

// TestRunLayers fetches and reads stand-ins for all the originals. It is the only test that does, as
// they are large.
func TestRunLayers(t *testing.T) {
	files := smallWorld(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(files[r.URL.Path[1:]])
	}))
	defer server.Close()
	var sources []download
	for name, data := range files {
		sources = append(sources, download{
			name: name, url: server.URL + "/" + name, size: int64(len(data)), whole: true,
			sha256: fmt.Sprintf("%x", sha256.Sum256(data)),
		})
	}
	dir := t.TempDir()
	args := []string{"layers", "-data", dir, "-cache", filepath.Join(dir, "cache")}
	var out bytes.Buffer
	if err := run(context.Background(), args, &out, sources); err != nil {
		t.Fatal(err)
	}
	l, err := readLayers(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name     string
		layer    []byte
		lon, lat float64
		want     byte
	}{
		{"land", l.land, 10, 5, 'a'},
		{"sea", l.land, 30, 5, '0'},
		{"northern climate", l.climate, 10, 5, '1'},
		{"southern climate", l.climate, 10, -5, '2'},
		{"mountain", l.relief, 5, 5, 'k'},
		{"sea floor", l.relief, 8, 5, '0'},
		{"no crops in the first block", l.crop, -100, 40, '0'},
		{"crops in the second block", l.crop, 10, 40, 'd'},
		{"kept lake", l.feature, 4, 4, featureLake},
		{"other lake", l.feature, 10.5, 4, none},
		{"delta", l.feature, 12, 12, featureWet},
		{"prairie", l.feature, 17, 12, featureGrass},
	} {
		// The second block has 8.6 of about 66 square kilometres in each cell at 40 N, which is 13%.
		if got := tt.layer[place(t, tt.lon, tt.lat)]; got != tt.want {
			t.Errorf("%s: got %c, want %c", tt.name, got, tt.want)
		}
	}
	if err := run(context.Background(), args, &out, nil); err == nil {
		t.Error("no error without files")
	}
	sources[0].sha256, sources[0].name = "", "new"
	if err := run(context.Background(), args, &out, sources); err == nil {
		t.Error("no error for a wrong hash")
	}
}
