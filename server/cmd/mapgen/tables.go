package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// town is a row of towns.csv. It becomes a land province.
type town struct {
	key, name, province, culture string
	at                           point
	sources                      []string
	circa                        bool
}

// sea is a row of seas.csv: a name and a point from which the sea zone grows.
type sea struct {
	key, name string
	at        point
	sources   []string
}

// override is a row of overrides.csv. It sets the terrain of the hex that holds a point.
type override struct {
	name    string
	at      point
	terrain byte
}

// water marks sea before it is divided into coast and ocean.
const water = 'o'

// makeLand makes a hex land and leaves the kind to the terrain rules.
const makeLand = 'l'

var terrainLetters = map[string]byte{
	"plains": 'p', "farmland": 'a', "forest": 'f', "jungle": 'j', "hills": 'h', "mountains": 'm',
	"desert": 'd', "tundra": 't', "swamp": 's', "water": water, "land": makeLand,
}

// row is a line of a table. It collects what is wrong with the line.
type row struct {
	fields   map[string]string
	problems []string
}

func (r *row) fail(format string, args ...any) {
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

// text returns a field that must not be empty.
func (r *row) text(column string) string {
	value := r.fields[column]
	if strings.TrimSpace(value) != value || value == "" {
		r.fail("%s must not be empty or have spaces around it", column)
	}
	return value
}

func (r *row) sources() []string {
	list := strings.Split(r.text("sources"), " | ")
	for i, s := range list {
		if list[i] = strings.TrimSpace(s); list[i] == "" {
			r.fail("sources has an empty source")
		}
	}
	return list
}

func (r *row) point() point {
	coordinate := func(column string, limit float64) int64 {
		value, err := strconv.ParseFloat(r.fields[column], 64)
		if err != nil || !(value >= -limit && value <= limit) {
			r.fail("%s must be a number from %v to %v", column, -limit, limit)
			return 0
		}
		return micro(value)
	}
	return point{coordinate("lon", 180), coordinate("lat", 90)}
}

// readTable calls parse for each line of a CSV file with the given columns. It returns every problem.
func readTable(dir, name string, columns []string, parse func(*row)) (err error) {
	f, err := os.Open(filepath.Join(dir, name)) //nolint:gosec // The operator chooses the directory.
	if err != nil {
		return fmt.Errorf("read table: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	in := csv.NewReader(f)
	header, err := in.Read()
	if err != nil {
		return fmt.Errorf("%s: read header: %w", name, err)
	}
	if !slices.Equal(header, columns) {
		return fmt.Errorf("%s: the columns are %q, want %q", name, header, columns)
	}
	var problems []error
	for {
		fields, err := in.Read()
		if errors.Is(err, io.EOF) {
			return errors.Join(problems...)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		line, _ := in.FieldPos(0)
		r := &row{fields: make(map[string]string, len(columns))}
		for i, column := range columns {
			r.fields[column] = fields[i]
		}
		parse(r)
		for _, problem := range r.problems {
			problems = append(problems, fmt.Errorf("%s:%d: %s", name, line, problem))
		}
	}
}

// readTowns returns the towns in order of their keys.
func readTowns(dir string) ([]town, error) {
	var out []town
	seen := map[string]bool{}
	columns := []string{"key", "name", "province_name", "culture", "lon", "lat", "sources", "circa"}
	err := readTable(dir, "towns.csv", columns, func(r *row) {
		t := town{
			key: r.text("key"), name: r.text("name"), province: r.text("province_name"),
			culture: r.text("culture"), at: r.point(), sources: r.sources(), circa: r.fields["circa"] == "true",
		}
		if !t.circa && r.fields["circa"] != "" {
			r.fail("circa must be true or empty")
		}
		if seen[t.key] {
			r.fail("key %q is used twice", t.key)
		}
		seen[t.key] = true
		out = append(out, t)
	})
	if err == nil && len(out) == 0 {
		err = errors.New("towns.csv has no towns")
	}
	slices.SortFunc(out, func(a, b town) int { return strings.Compare(a.key, b.key) })
	return out, err
}

// readSeas returns the seas in order of their keys.
func readSeas(dir string) ([]sea, error) {
	var out []sea
	seen := map[string]bool{}
	err := readTable(dir, "seas.csv", []string{"key", "name", "lon", "lat", "sources"}, func(r *row) {
		s := sea{key: r.text("key"), name: r.text("name"), at: r.point(), sources: r.sources()}
		if seen[s.key] {
			r.fail("key %q is used twice", s.key)
		}
		seen[s.key] = true
		out = append(out, s)
	})
	slices.SortFunc(out, func(a, b sea) int { return strings.Compare(a.key, b.key) })
	return out, err
}

func readOverrides(dir string) (map[hex]override, error) {
	out := map[hex]override{}
	columns := []string{"name", "lon", "lat", "terrain", "reason", "sources"}
	err := readTable(dir, "overrides.csv", columns, func(r *row) {
		o := override{name: r.text("name"), at: r.point(), terrain: terrainLetters[r.text("terrain")]}
		r.text("reason")
		r.sources()
		if o.terrain == 0 {
			r.fail("unknown terrain %q", r.fields["terrain"])
		}
		h, ok := hexAt(o.at)
		if !ok {
			r.fail("%s is outside the map", o.name)
		}
		if other, taken := out[h]; ok && taken {
			r.fail("%s is on the same hex as %s", o.name, other.name)
		}
		out[h] = o
	})
	return out, err
}
