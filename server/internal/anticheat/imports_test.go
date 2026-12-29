package anticheat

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

// The same rules as in .golangci.yml: nothing but the server itself knows of the signals, so that they cannot get into a view, an
// answer or the simulation, and this package knows nothing of payments, sockets or bots.
func TestWhoKnowsOfTheSignals(t *testing.T) {
	const ours = "github.com/dobizz/imperyalismo/server/"
	may := []string{ours + "internal/sim/kernel", ours + "internal/sim/trade", ours + "internal/store"}
	files, users := 0, 0
	err := fs.WalkDir(os.DirFS("../.."), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), "../../"+path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		files++
		for _, i := range file.Imports {
			p, _ := strconv.Unquote(i.Path.Value)
			if p == ours+"internal/anticheat" {
				if users++; !strings.HasPrefix(path, "cmd/gameserver/") {
					t.Errorf("%s imports %s", path, p)
				}
			}
			if strings.HasPrefix(path, "internal/anticheat/") && strings.Contains(p, ".") && !slices.Contains(may, p) {
				t.Errorf("%s imports %s", path, p)
			}
		}
		return nil
	})
	if err != nil || files < 100 || users == 0 {
		t.Errorf("%d files, %d of which use the signals, %v", files, users, err)
	}
}
