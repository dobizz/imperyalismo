package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// digits write the numbers 0 to 35 as one character each.
const digits = "0123456789abcdefghijklmnopqrstuvwxyz"

const none = '.'

// Letters of the feature layer.
const (
	featureLake  = 'l' // one of the lakes in keptLakes
	featureWet   = 'w' // a named wetland or river delta
	featureGrass = 'g' // a named natural grassland
)

var (
	// keptLakes are large enough for ships to matter. Every other lake counts as land.
	// The Caspian Sea is not a lake in Natural Earth's land data, but water already.
	keptLakes = []string{"Lake Superior", "Lake Michigan", "Lake Huron", "Lake Victoria"}
	// grasslands are steppes and prairies that the climate alone would make into forest or jungle.
	grasslands  = []string{"PAMPAS", "GREAT PLAINS", "PONTIC STEPPE", "KAZAKH STEPPE", "LLANOS", "Alföld"}
	wetlandType = []string{"Wetlands", "Delta"}
)

// layers hold what the original data says about each hex, one character for a hex. They are small
// enough to commit, so that generating the map needs no download.
type layers struct {
	land    []byte // tenths of the hex that are land, from 0 to a
	climate []byte // the Köppen-Geiger class, from 1 to u, or none
	relief  []byte // highest minus lowest point in units of 100 m
	crop    []byte // percent of the hex used as cropland in 1500
	feature []byte // a feature letter, or none
}

func (l *layers) files() []struct {
	name, allowed string
	data          *[]byte
} {
	return []struct {
		name, allowed string
		data          *[]byte
	}{
		{"land.txt", digits[:11], &l.land},
		{"climate.txt", string(none) + digits[1:31], &l.climate},
		{"relief.txt", digits, &l.relief},
		{"crop.txt", digits, &l.crop},
		{"feature.txt", string([]byte{none, featureLake, featureWet, featureGrass}), &l.feature},
	}
}

func digit(b byte) int { return strings.IndexByte(digits, b) }

func toDigit(n int64) byte { return digits[min(max(n, 0), int64(len(digits)-1))] }

// write stores each layer as a text file with one line for each row of the map.
func (l *layers) write(dir string) error {
	for _, f := range l.files() {
		var text bytes.Buffer
		for line := range slices.Chunk(*f.data, width) {
			text.Write(line)
			text.WriteByte('\n')
		}
		if err := writeFile(filepath.Join(dir, f.name), text.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

func readLayers(dir string) (*layers, error) {
	l := &layers{}
	for _, f := range l.files() {
		text, err := os.ReadFile(filepath.Join(dir, f.name)) //nolint:gosec // The operator chooses the directory.
		if err != nil {
			return nil, fmt.Errorf("read layer: %w", err)
		}
		lines := bytes.Split(bytes.TrimSuffix(text, []byte("\n")), []byte("\n"))
		if len(lines) != height {
			return nil, fmt.Errorf("%s has %d lines, want %d", f.name, len(lines), height)
		}
		for i, line := range lines {
			if len(line) != width || len(bytes.Trim(line, f.allowed)) > 0 {
				return nil, fmt.Errorf("%s:%d: want %d characters from %q", f.name, i+1, width, f.allowed)
			}
			*f.data = append(*f.data, line...)
		}
	}
	return l, nil
}

// buildLayers derives the layers from the original files.
func buildLayers(files map[string][]byte) (*layers, error) {
	land, err := parseGeoJSON(files[landFile])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", landFile, err)
	}
	lakes, err := parseGeoJSON(files[lakesFile])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", lakesFile, err)
	}
	regions, err := parseGeoJSON(files[regionsFile])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", regionsFile, err)
	}
	fields, err := decodeCropland(files[croplands], hydeBlocks)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", croplands, err)
	}
	relief, err := reliefLayer(files[reliefFile])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", reliefFile, err)
	}
	climate, err := climateLayer(files[climateFile])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", climateFile, err)
	}
	l := &layers{climate: climate, relief: relief, crop: cropLayer(fields)}

	cells := cover(land, func(feature) bool { return true })
	l.land = make([]byte, width*height)
	for h, n := range cells {
		l.land[h] = toDigit(int64(n * 10 / cellsInHex))
	}
	l.feature = bytes.Repeat([]byte{none}, width*height)
	for _, f := range []struct {
		letter byte
		cells  []int
	}{
		// A later kind wins.
		{featureGrass, cover(regions, func(f feature) bool { return slices.Contains(grasslands, f.name) })},
		{featureWet, cover(regions, func(f feature) bool { return slices.Contains(wetlandType, f.class) })},
		{featureLake, cover(lakes, func(f feature) bool { return slices.Contains(keptLakes, f.name) })},
	} {
		for h, n := range f.cells {
			if 2*n >= cellsInHex {
				l.feature[h] = f.letter
			}
		}
	}
	return l, nil
}

// cover returns the number of cells in each hex that the wanted features cover.
func cover(features []feature, want func(feature) bool) []int {
	r := newRaster()
	for _, f := range features {
		if want(f) {
			r.fill(f, true)
		}
	}
	return r.count()
}

// climateLayer returns the most common climate class in each hex. The lowest number wins a tie.
func climateLayer(archive []byte) ([]byte, error) {
	const member = "1901_1930/koppen_geiger_0p1.tif"
	pixels, wide, high, err := readClimate(archive, member)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", member, err)
	}
	if wide != 3600 || high != 1800 {
		return nil, fmt.Errorf("%s has %d x %d pixels, want 3600 x 1800", member, wide, high)
	}
	const classes = 30
	counts := make([][classes + 1]int, width*height)
	// A pixel covers 0.1 degrees. The first one starts at 90 N 180 W.
	position := func(x, y int) point {
		return point{-180*degree + int64(x)*cell + cell/2, 90*degree - int64(y)*cell - cell/2}
	}
	eachCell(wide, high, position, func(i int, h hex) {
		if class := pixels[i]; class > 0 && class <= classes {
			counts[h][class]++
		}
	})
	out := make([]byte, len(counts))
	for h, n := range counts {
		best := 0
		for class := range n {
			if n[class] > n[best] {
				best = class
			}
		}
		out[h] = none
		if best > 0 {
			out[h] = digits[best]
		}
	}
	return out, nil
}

func readClimate(archive []byte, member string) (pixels []byte, wide, high int, err error) {
	z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, 0, 0, err
	}
	f, err := z.Open(member)
	if err != nil {
		return nil, 0, 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	data, err := io.ReadAll(io.LimitReader(f, 1<<24))
	if err != nil {
		return nil, 0, 0, err
	}
	return decodeTIFF(data)
}

// reliefLayer returns the difference between the highest and lowest point of each hex. The sea floor
// counts as sea level.
func reliefLayer(data []byte) ([]byte, error) {
	const wide, high = 4320, 2160 // points 5 minutes apart, from 90 N 0 E
	if len(data) != 2*wide*high {
		return nil, fmt.Errorf("has %d bytes, want %d", len(data), 2*wide*high)
	}
	low, top := make([]int64, width*height), make([]int64, width*height)
	for h := range low {
		low[h] = 1 << 15
	}
	position := func(x, y int) point {
		return point{int64(x) * degree / 12, 90*degree - int64(y)*degree/12}
	}
	eachCell(wide, high, position, func(i int, h hex) {
		meters := max(0, int64(int16(binary.BigEndian.Uint16(data[2*i:])))) //nolint:gosec // Stored as signed.
		low[h], top[h] = min(low[h], meters), max(top[h], meters)
	})
	out := make([]byte, width*height)
	for h := range out {
		out[h] = toDigit((top[h] - low[h]) / 100)
	}
	return out, nil
}

// cropLayer returns the share of each hex that is cropland. It compares with the area of the cells and
// not of the hex, because some rows of hexes hold one row of cells more than others.
func cropLayer(fields []int64) []byte {
	crops, all := make([]int64, width*height), make([]int64, width*height) // in thousandths of a square kilometre
	position := func(x, y int) point {
		return point{-180*degree + (2*int64(x)+1)*degree/24, 90*degree - (2*int64(y)+1)*degree/24}
	}
	// One degree is about 111.2 km, so a cell at the equator has 85.87 square kilometres.
	size := make([]int64, hydeY)
	for y := range size {
		size[y] = 85_870 * cosine(position(0, y).lat) / 1_000_000
	}
	eachCell(hydeX, hydeY, position, func(i int, h hex) {
		crops[h] += fields[i]
		all[h] += size[i/hydeX]
	})
	out := make([]byte, width*height)
	for h := range out {
		out[h] = toDigit(crops[h] * 100 / all[h])
	}
	return out
}
