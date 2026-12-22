package main

import (
	"math"
	"slices"
	"testing"
)

func TestHexAt(t *testing.T) {
	for _, tt := range []struct {
		name     string
		at       point
		row, col int
		ok       bool
	}{
		{"north-west corner", point{-168_999_999, 78 * degree}, 0, 0, true},
		{"last column", point{-169_000_001, 77 * degree}, 1, 359, true},
		{"seam in an even row", point{-169 * degree, 77_500_000}, 0, 0, true},
		{"odd rows lie further east", point{-169 * degree, 77 * degree}, 1, 359, true},
		{"antimeridian", point{180 * degree, 77_500_000}, 0, 349, true},
		{"antimeridian from the other side", point{-180 * degree, 77_500_000}, 0, 349, true},
		{"last row", point{0, southEdge + 1}, 149, 168, true},
		{"too far south", point{0, southEdge}, 0, 0, false},
		{"too far north", point{0, northEdge + 1}, 0, 0, false},
	} {
		h, ok := hexAt(tt.at)
		if ok != tt.ok || h.row() != tt.row || h.col() != tt.col {
			t.Errorf("%s: got row %d, column %d, %v", tt.name, h.row(), h.col(), ok)
		}
	}
	for h := range hex(width * height) {
		if got, ok := hexAt(h.center()); !ok || got != h {
			t.Fatalf("the center of %d is in %d", h, got)
		}
	}
}

func TestNeighborsAndDistance(t *testing.T) {
	if got, want := at(0, 0).neighbors(), []hex{at(0, 359), at(0, 1), at(1, 359), at(1, 0)}; !slices.Equal(got, want) {
		t.Errorf("neighbors of the first hex are %v, want %v", got, want)
	}
	if got, want := at(1, 359).neighbors(),
		[]hex{at(1, 358), at(1, 0), at(0, 359), at(0, 0), at(2, 359), at(2, 0)}; !slices.Equal(got, want) {
		t.Errorf("neighbors at the seam are %v, want %v", got, want)
	}
	// The formula must agree with counting steps.
	for _, from := range []hex{at(0, 0), at(71, 359), at(72, 100)} {
		far := map[hex]int{from: 0}
		for queue := []hex{from}; len(queue) > 0; queue = queue[1:] {
			for _, n := range queue[0].neighbors() {
				if _, seen := far[n]; !seen {
					far[n] = far[queue[0]] + 1
					queue = append(queue, n)
				}
			}
		}
		for h, want := range far {
			if got := distance(from, h); got != want {
				t.Fatalf("distance(%d, %d) = %d, want %d", from, h, got, want)
			}
		}
	}
}

func TestCosine(t *testing.T) {
	for lat := -90; lat <= 90; lat++ {
		want := math.Cos(float64(lat) * math.Pi / 180)
		if got := float64(cosine(int64(lat)*degree)) / 1e6; math.Abs(got-want) > 0.002 {
			t.Errorf("cosine(%d) = %f, want %f", lat, got, want)
		}
	}
}

func TestGroundDistance(t *testing.T) {
	north := point{0, 60 * degree}
	if groundDistance(north, point{degree, 60 * degree}) >= groundDistance(north, point{0, 61 * degree}) {
		t.Error("a degree of longitude should be shorter than one of latitude in the north")
	}
	a, b := point{179_500_000, 0}, point{-179_500_000, 0}
	if got := groundDistance(a, b); got != degree*degree {
		t.Errorf("distance over the antimeridian is %d", got)
	}
}

func TestPointString(t *testing.T) {
	for _, tt := range []struct {
		at   point
		want string
	}{{point{28_980_000, 41_010_000}, "41.01N 28.98E"}, {point{-70 * degree, -500_000}, "0.50S 70W"}} {
		if got := tt.at.String(); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}
