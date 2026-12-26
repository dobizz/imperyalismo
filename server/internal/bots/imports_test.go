package bots_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The same lists as in .golangci.yml.
var (
	ours       = "github.com/dobizz/imperyalismo/server/internal/"
	brainsMay  = []string{"cmp", "container/heap", "container/list", "context", "errors", "fmt", "iter", "maps", "math", "math/bits", "math/rand/v2", "slices", "sort", "strconv", "strings", "unicode", "unicode/utf8", "google.golang.org/protobuf/proto", ours + "bots", ours + "content", ours + "gen/imperyalismo/v1"}
	trialsMay  = []string{ours + "bots", ours + "bots/driver", ours + "content", ours + "gen/imperyalismo/v1", ours + "sim/kernel", ours + "sim/state", ours + "sim/victory", ours + "sim/vision"}
	driversMay = []string{"google.golang.org/protobuf/proto", ours + "bots", ours + "content", ours + "gateway", ours + "gen/imperyalismo/v1", ours + "match", ours + "sim/kernel", ours + "sim/vision", ours + "store", ours + "telemetry"}
)

// refused returns the imports that the file of this package or one below it may not have.
func refused(path string, imports []string) []string {
	var bad []string
	for _, p := range imports {
		allowed := slices.Contains(brainsMay, p)
		if strings.HasPrefix(path, "driver/") {
			standard := !strings.Contains(strings.Split(p, "/")[0], ".")
			allowed = standard || slices.Contains(driversMay, p)
		}
		if strings.HasPrefix(path, "trial/") { // It has no clock, network or files.
			allowed = slices.Contains(trialsMay, p) || slices.Contains([]string{"context", "encoding/binary", "errors", "fmt"}, p)
		}
		if !allowed {
			bad = append(bad, p)
		}
	}
	return bad
}

func TestBotsImportNothingOfTheWorld(t *testing.T) {
	files := os.DirFS(".")
	checked := map[bool]int{} // By whether it is part of the driver.
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		var imports []string
		for _, i := range file.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				return err
			}
			imports = append(imports, p)
		}
		checked[strings.HasPrefix(path, "driver/")]++
		if bad := refused(path, imports); bad != nil {
			t.Errorf("%s must not import %v", path, bad)
		}
		return nil
	})
	if err != nil || checked[false] == 0 || checked[true] == 0 {
		t.Fatalf("checked %v files, %v", checked, err)
	}
}

func TestImportsThatAreRefused(t *testing.T) {
	world, state, military := ours+"sim/world", ours+"sim/state", ours+"sim/military"
	for path, imports := range map[string][]string{
		"brain.go":         {world, state, military, ours + "sim/vision", ours + "sim/kernel", ours + "match", "time", "os", "math/rand"},
		"planner/trade.go": {world, ours + "store"},
		"trial/trial.go":   {world, military, ours + "bots/planner", ours + "store", "time", "sync", "os"},
		"driver/driver.go": {world, state, military, ours + "sim/economy", "github.com/jackc/pgx/v5"},
	} {
		if got := refused(path, imports); !slices.Equal(got, imports) {
			t.Errorf("%s: only %v of %v are refused", path, got, imports)
		}
	}
}
