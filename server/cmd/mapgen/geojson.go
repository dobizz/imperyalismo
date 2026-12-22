package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

// The raster that polygons are drawn on has cells of 0.1 degrees, so 10 x 9 cells make up a hex.
const (
	cell       = degree / 10
	cellsX     = width * 10
	cellsY     = height * 9
	cellsInHex = 90
)

// ring is a closed line. The last point repeats the first.
type ring []point

// feature is one named area of a GeoJSON file.
type feature struct {
	name, class string
	rings       []ring
}

func parseGeoJSON(data []byte) ([]feature, error) {
	var file struct {
		Features []struct {
			// Natural Earth is not consistent about case. The decoder ignores it.
			Properties struct {
				Name       string
				FeatureCla string
			}
			Geometry struct {
				Type        string
				Coordinates json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse GeoJSON: %w", err)
	}
	out := make([]feature, 0, len(file.Features))
	for i, f := range file.Features {
		var polygons [][][][2]float64
		var err error
		switch f.Geometry.Type {
		case "MultiPolygon":
			err = json.Unmarshal(f.Geometry.Coordinates, &polygons)
		case "Polygon":
			polygons = make([][][][2]float64, 1)
			err = json.Unmarshal(f.Geometry.Coordinates, &polygons[0])
		default:
			err = fmt.Errorf("unsupported geometry %q", f.Geometry.Type)
		}
		if err != nil {
			return nil, fmt.Errorf("feature %d: %w", i, err)
		}
		item := feature{name: f.Properties.Name, class: f.Properties.FeatureCla}
		for _, polygon := range polygons {
			for _, line := range polygon {
				r := make(ring, len(line))
				for j, p := range line {
					r[j] = point{micro(p[0]), micro(p[1])}
				}
				item.rings = append(item.rings, r)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// micro converts degrees to microdegrees. One multiplication and a rounding give the same result on
// every processor, because there is no addition to fuse the multiplication with.
func micro(degrees float64) int64 { return int64(math.Round(degrees * degree)) }

// raster holds one value for each cell of 0.1 degrees, from the seam eastward and from north to south.
type raster []bool

func newRaster() raster { return make(raster, cellsX*cellsY) }

// fill sets the cells whose center is inside f. A hole in a polygon is outside.
func (r raster) fill(f feature, value bool) {
	crossings := make(map[int][]int64) // by raster row
	for _, line := range f.rings {
		for i := 1; i < len(line); i++ {
			a, b := line[i-1], line[i]
			if a.lat > b.lat {
				a, b = b, a
			}
			// Row y has latitude northEdge - cell/2 - y*cell. An edge covers latitudes from a up to,
			// but not including, b. So a row that passes through a corner is counted once.
			for y := max(0, ceilDiv(northEdge-cell/2-b.lat+1, cell)); y < cellsY; y++ {
				lat := int64(northEdge - cell/2 - y*cell)
				if lat < a.lat {
					break
				}
				lon := a.lon + floorDiv((lat-a.lat)*(b.lon-a.lon), b.lat-a.lat)
				crossings[int(y)] = append(crossings[int(y)], lon)
			}
		}
	}
	for y, list := range crossings {
		slices.Sort(list)
		for i := 1; i < len(list); i += 2 {
			// Cell x has longitude seam + cell/2 + x*cell.
			for x := ceilDiv(list[i-1]-seam-cell/2, cell); x*cell+cell/2+seam < list[i]; x++ {
				r[y*cellsX+int(mod(x, cellsX))] = value
			}
		}
	}
}

// count returns the number of cells that are set in each hex.
func (r raster) count() []int {
	out := make([]int, width*height)
	for i, set := range r {
		if set {
			row, x := i/cellsX/9, i%cellsX
			out[at(row, mod(x-5*(row%2), cellsX)/10)]++
		}
	}
	return out
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func ceilDiv(a, b int64) int64 { return -floorDiv(-a, b) }
