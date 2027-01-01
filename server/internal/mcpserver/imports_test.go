package mcpserver

import (
	"go/build"
	"slices"
	"strings"
	"testing"
)

const ours = "github.com/dobizz/imperyalismo/server/"

var (
	// may are the packages that the code here may import, besides the standard library. They are those of .golangci.yml. The
	// messages of the protocol are the form in which sim/vision hands out a view. They have no way to get at anything else.
	may = []string{
		"github.com/coreos/go-oidc/v3/oidc", "github.com/modelcontextprotocol/go-sdk/jsonrpc", "github.com/modelcontextprotocol/go-sdk/mcp",
		"github.com/modelcontextprotocol/go-sdk/oauthex", "google.golang.org/protobuf/reflect/protoreflect", ours + "internal/gen/imperyalismo/v1", ours + "internal/sim/vision", ours + "internal/store", ours + "internal/telemetry",
	}
	// mayComeAlong are those of this module that others bring. sim/vision makes views from the state, so it brings the rest of
	// the simulation, but nothing here can name that.
	mayComeAlong = []string{ours + "internal/content", ours + "internal/sim/", ours + "migrations"}
)

// refused returns the imports that the code here must not have.
func refused(imports []string) []string {
	return slices.DeleteFunc(slices.Clone(imports), func(p string) bool {
		return slices.Contains(may, p) || !strings.Contains(strings.Split(p, "/")[0], ".")
	})
}

// The tools of agents get what a player may see from sim/vision. No state, no running match and no payments.
func TestImports(t *testing.T) {
	t.Parallel()
	here, err := build.ImportDir(".", 0)
	if err != nil || len(here.GoFiles) < 4 {
		t.Fatalf("read %v, %v", here.GoFiles, err)
	}
	if bad := refused(here.Imports); len(bad) > 0 {
		t.Errorf("the endpoint for agents may not import %v", bad)
	}
	for _, p := range []string{"sim/state", "sim/world", "sim/kernel", "content", "match", "gateway", "lobby", "billing", "httpapi", "mcpserver/mcptest"} {
		if len(refused([]string{ours + "internal/" + p})) == 0 {
			t.Errorf("importing %s is not refused", p)
		}
	}

	seen := map[string]bool{}
	next := slices.Clone(here.Imports)
	for len(next) > 0 {
		p := next[0]
		next = next[1:]
		within, own := strings.CutPrefix(p, ours)
		if !own || seen[p] {
			continue
		}
		seen[p] = true
		if !slices.Contains(may, p) && !slices.ContainsFunc(mayComeAlong, func(allowed string) bool {
			return p == allowed || strings.HasSuffix(allowed, "/") && strings.HasPrefix(p, allowed)
		}) {
			t.Errorf("%s comes along with the endpoint for agents", p)
		}
		pkg, err := build.ImportDir("../../"+within, 0)
		if err != nil {
			t.Fatal(err)
		}
		next = append(next, pkg.Imports...)
	}
	if !seen[ours+"internal/store"] {
		t.Errorf("only %v was read", seen)
	}
}
