package main

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// check returns everything that is wrong with a finished map. It uses only the provinces and not how
// they were made, so it can judge the committed files.
//
// Every hex must be in one province. A sea zone must be connected. A land province must be connected
// too, except that it may have further islands: landmasses that it has entirely to itself.
func check(provinces []content.Province) []error {
	var problems []error
	report := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }

	owner := make([]int, width*height)
	terrain := make([]byte, width*height)
	for h := range owner {
		owner[h] = -1
	}
	for i, p := range provinces {
		for _, run := range p.Tiles {
			if run.Row < 0 || run.Row >= height || run.Col < 0 || run.Col+int64(len(run.Terrain)) > width {
				report("%s has tiles outside the map in row %d", p.Key, run.Row)
				continue
			}
			for j := range len(run.Terrain) {
				h := at(int(run.Row), int(run.Col)+j)
				if other := owner[h]; other >= 0 {
					report("row %d, column %d is in both %s and %s", h.row(), h.col(), provinces[other].Key, p.Key)
				}
				owner[h], terrain[h] = i, run.Terrain[j]
			}
		}
	}
	for h, i := range owner {
		if i < 0 {
			report("row %d, column %d is in no province", hex(h).row(), hex(h).col())
		}
	}
	if len(problems) > 0 {
		return problems // the rules below need a complete map
	}

	towns := map[hex]string{}
	home := map[int]hex{}
	for i, p := range provinces {
		if p.Type != content.ProvinceLand {
			continue
		}
		if p.Town.Row < 0 || p.Town.Row >= height || p.Town.Col < 0 || p.Town.Col >= width {
			report("the town of %s is outside the map", p.Key)
			continue
		}
		h := at(int(p.Town.Row), int(p.Town.Col))
		if owner[h] != i || isWater(terrain[h]) {
			report("the town of %s is not on land in its province", p.Key)
		}
		if other, ok := towns[h]; ok {
			report("the towns of %s and %s are on the same hex", other, p.Key)
		}
		towns[h], home[i] = p.Key, h
	}
	landOf := make([]int, width*height) // the landmass of each hex, or 0 for water
	var landmasses [][]hex
	for i, area := range areas(labels(func(h hex) bool { return !isWater(terrain[h]) })) {
		landmasses = append(landmasses, area)
		for _, h := range area {
			landOf[h] = i + 1
		}
	}
	parts := map[int]int{}
	for _, area := range areas(owner) {
		i := owner[area[0]]
		p := provinces[i]
		if p.Type == content.ProvinceSea {
			if parts[i]++; parts[i] == 2 {
				report("sea zone %s is not connected", p.Key)
			}
			continue
		}
		start, hasTown := home[i]
		if hasTown && slices.Contains(area, start) {
			continue
		}
		if mass := landOf[area[0]]; mass > 0 && len(landmasses[mass-1]) != len(area) {
			report("province %s is not connected: the part at row %d, column %d is not an island of its own",
				p.Key, area[0].row(), area[0].col())
		}
	}
	for h, letter := range terrain {
		if !isWater(letter) {
			continue
		}
		coast := false
		for _, n := range hex(h).neighbors() {
			coast = coast || !isWater(terrain[n])
		}
		if coast != (letter == 'c') {
			report("row %d, column %d: water is coast if and only if it is next to land", hex(h).row(), hex(h).col())
		}
	}
	return problems
}
