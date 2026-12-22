package main

import (
	"fmt"
	"strings"
)

// Limits of the terrain rules. README.md explains them.
const (
	landTenths      = 5  // a hex is land if at least this many tenths of it are
	mountainRelief  = 16 // in units of 100 m
	hillRelief      = 7
	farmlandPercent = 8
	oasisPercent    = 2  // in hot deserts, where the fields are a narrow strip along a river
	pondLimit       = 12 // hexes
)

// Köppen-Geiger classes.
const (
	climateAf  = 1
	climateAm  = 2
	climateAw  = 3
	climateBWh = 4
	climateBWk = 5
	climateBSh = 6
	climateBSk = 7
	climateCsa = 8
	climateET  = 29
	climateEF  = 30
)

func isWater(letter byte) bool { return letter == 'c' || letter == water }

// makeTerrain returns a terrain letter for each hex. It turns small waters that have no sea zone into
// land, and reports an error for large ones.
func makeTerrain(l *layers, overrides map[hex]override, seas []sea) (terrain []byte, notes []string, err error) {
	out := make([]byte, width*height)
	for h := range hex(len(out)) {
		switch o, ok := overrides[h]; {
		case ok && o.terrain != makeLand:
			out[h] = o.terrain
		case !ok && (digit(l.land[h]) < landTenths || l.feature[h] == featureLake):
			out[h] = water
		default:
			out[h] = l.landTerrain(h)
		}
	}
	named := map[hex]bool{}
	for _, s := range seas {
		h, ok := hexAt(s.at)
		if !ok || out[h] != water {
			return nil, nil, fmt.Errorf("sea %s does not start on water", s.key)
		}
		named[h] = true
	}
	for _, area := range areas(labels(func(h hex) bool { return out[h] == water })) {
		kept := false
		for _, h := range area {
			kept = kept || named[h]
		}
		if kept {
			continue
		}
		if len(area) > pondLimit {
			return nil, nil, fmt.Errorf("%d hexes of water near %s have no sea zone: add one to seas.csv",
				len(area), area[0].center())
		}
		notes = append(notes, fmt.Sprintf("Filled %d hexes of water near %s, which no sea zone reaches", len(area), area[0].center()))
		for _, h := range area {
			if o, ok := overrides[h]; ok {
				return nil, nil, fmt.Errorf("override %s makes water that no sea zone reaches", o.name)
			}
			out[h] = l.landTerrain(h)
		}
	}
	for h := range hex(len(out)) {
		if out[h] != water {
			continue
		}
		for _, n := range h.neighbors() {
			if !isWater(out[n]) {
				out[h] = 'c'
				break
			}
		}
	}
	return out, notes, nil
}

// landTerrain applies the terrain rules in order. The first that fits wins.
func (l *layers) landTerrain(h hex) byte {
	relief, climate := digit(l.relief[h]), digit(l.climateNear(h))
	switch {
	case relief >= mountainRelief:
		return 'm'
	case climate == climateET || climate == climateEF:
		return 't'
	case digit(l.crop[h]) >= farmlandPercent, climate == climateBWh && digit(l.crop[h]) >= oasisPercent:
		return 'a'
	case l.feature[h] == featureWet:
		return 's'
	case relief >= hillRelief:
		return 'h'
	case climate == climateBWh || climate == climateBWk:
		return 'd'
	case l.feature[h] == featureGrass, climate == climateAw, climate == climateBSh, climate == climateBSk,
		climate == climateCsa:
		return 'p'
	case climate == climateAf || climate == climateAm:
		return 'j'
	}
	return 'f' // the other temperate and cold climates
}

// climateNear returns the climate class of h, or of the nearest hex that has one.
func (l *layers) climateNear(h hex) byte {
	seen := map[hex]bool{h: true}
	for queue := []hex{h}; len(queue) > 0; queue = queue[1:] {
		if letter := l.climate[queue[0]]; letter != none {
			return letter
		}
		for _, n := range queue[0].neighbors() {
			if !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return none
}

// String writes a point as degrees.
func (p point) String() string {
	part := func(v int64, positive, negative string) string {
		if v < 0 {
			positive = negative
		}
		text := fmt.Sprintf("%d.%02d", abs(v)/degree, abs(v)%degree/10_000)
		return strings.TrimSuffix(text, ".00") + positive
	}
	return part(p.lat, "N", "S") + " " + part(p.lon, "E", "W")
}
