package billing_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// This file guards the promise of docs/design/monetization.md that payment changes nothing in a match but which nation a
// player has. The rules are those of .golangci.yml, which sees only what a file itself imports. Here they hold for what
// comes along indirectly too.

const module = "github.com/dobizz/imperyalismo/server/"

var (
	// mayAsk are the packages that may ask what a player has paid for, besides billing itself.
	mayAsk = []string{"cmd/admin", "cmd/e2edb", "cmd/gameserver", "internal/lobby"}
	// mayReach get there through the lobby, and must not ask themselves.
	mayReach = append([]string{"internal/httpapi"}, mayAsk...)
	// simMay and billingMay are all that the two consist of, with everything that comes along. They have nothing in common,
	// so that no package can carry something from one to the other.
	simMay     = []string{"internal/content", "internal/gen/imperyalismo/v1", "internal/sim"}
	billingMay = []string{"internal/auth", "internal/billing", "internal/store", "internal/telemetry", "migrations"}
)

// imports has the packages of this module that each of its packages imports, without the path of the module.
type imports struct{ code, tests map[string][]string }

// add notes what a file imports.
func (i imports) add(file, imported string) {
	list := i.code
	if strings.HasSuffix(file, "_test.go") {
		list = i.tests
	}
	if from := path.Dir(file); !slices.Contains(list[from], imported) {
		list[from] = append(slices.Clone(list[from]), imported)
	}
}

// goFiles parses all files of the module, whatever their build tags say. It leaves out what the go command leaves out.
func goFiles(t *testing.T, mode parser.Mode, each func(name string, file *ast.File)) {
	t.Helper()
	const root = "../.."
	err := fs.WalkDir(os.DirFS(root), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "testdata" || entry.Name() == "bin") {
			return fs.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path.Join(root, name), nil, mode)
		if err == nil {
			each(name, file)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readImports(t *testing.T) imports {
	t.Helper()
	all := imports{map[string][]string{}, map[string][]string{}}
	goFiles(t, parser.ImportsOnly, func(name string, file *ast.File) {
		for _, i := range file.Imports {
			if p, _ := strconv.Unquote(i.Path.Value); strings.HasPrefix(p, module) {
				all.add(name, strings.TrimPrefix(p, module))
			}
		}
	})
	return all
}

// within reports whether a package is one of the list or below one.
func within(pkg string, list ...string) bool {
	return slices.ContainsFunc(list, func(of string) bool { return pkg == of || strings.HasPrefix(pkg, of+"/") })
}

// chain returns the shortest way from a package to a bad one, or "". The first step can also be an import of its tests.
func (i imports) chain(from string, tests bool, bad func(pkg string) bool) string {
	ways, seen := [][]string{{from}}, map[string]bool{from: true}
	for len(ways) > 0 {
		way := ways[0]
		ways = ways[1:]
		here := way[len(way)-1]
		if len(way) > 1 && bad(here) {
			return strings.Join(way, " imports ")
		}
		next := slices.Clone(i.code[here])
		if tests && here == from {
			next = append(next, i.tests[here]...)
		}
		slices.Sort(next)
		for _, p := range next {
			if !seen[p] {
				seen[p] = true
				ways = append(ways, append(slices.Clone(way), p))
			}
		}
	}
	return ""
}

// problems returns every way in which payment and a match could touch, in words. A way that only leads to another one is left
// out, because it goes when that does.
func (i imports) problems() []string {
	var chains []string
	reasons := map[string]string{}
	note := func(chain, why string) {
		if chain != "" && reasons[chain] == "" {
			chains = append(chains, chain)
			reasons[chain] = why
		}
	}
	billing := func(pkg string) bool { return within(pkg, "internal/billing") }
	packages := maps.Clone(i.code)
	maps.Copy(packages, i.tests)
	for _, pkg := range slices.Sorted(maps.Keys(packages)) {
		switch {
		case within(pkg, "internal/sim"):
			note(i.chain(pkg, false, func(p string) bool { return !within(p, simMay...) }), "the simulation may know only of "+strings.Join(simMay, ", "))
			note(i.chain(pkg, true, billing), "not even the tests of the simulation may know of payment")
		case billing(pkg):
			note(i.chain(pkg, false, func(p string) bool { return !within(p, billingMay...) }), "billing may know only of "+strings.Join(billingMay, ", "))
			for _, p := range i.tests[pkg] { // Only directly: they use the API, which knows the rules of the lobby.
				if within(p, "internal/sim") {
					note(pkg+" imports "+p, "not even the tests of billing may import the simulation")
				}
			}
		default:
			if !slices.Contains(mayReach, pkg) {
				note(i.chain(pkg, false, billing), "only the lobby and programs may ask what a player has paid for")
			} else if !slices.Contains(mayAsk, pkg) && slices.ContainsFunc(i.code[pkg], billing) {
				note(pkg+" imports internal/billing", "only the lobby may ask what a player has paid for")
			}
		}
	}
	var found []string
	for _, chain := range chains {
		if !slices.ContainsFunc(chains, func(other string) bool { return strings.HasSuffix(chain, " imports "+other) }) {
			found = append(found, chain+": "+reasons[chain])
		}
	}
	return found
}

func TestPaymentAndMatchesShareNoCode(t *testing.T) {
	t.Parallel()
	all := readImports(t)
	for _, problem := range all.problems() {
		t.Error(problem)
	}
	if len(all.code) < 40 || len(all.code["internal/sim/state"]) == 0 || len(all.code["internal/billing"]) == 0 {
		t.Errorf("only %d packages were read", len(all.code))
	}
	for _, pkg := range mayAsk { // So that the list has no entry that is not needed.
		if !slices.ContainsFunc(all.code[pkg], func(p string) bool { return within(p, "internal/billing") }) {
			t.Errorf("%s does not ask what a player has paid for, so it need not be allowed to", pkg)
		}
	}
}

// planted are imports that somebody could add, and whether they are refused. TestLintRefusesPaymentInAMatch gives the same
// ones to the linter.
var planted = []struct {
	file, imports string
	refused       bool
}{
	{"internal/sim/kernel/planted.go", "internal/billing", true},
	{"internal/sim/state/planted.go", "internal/billing/paypal", true},
	{"internal/sim/planted/planted.go", "internal/billing/billingtest", true},
	{"internal/sim/state/planted_test.go", "internal/billing", true},
	{"internal/sim/state/planted.go", "internal/store", true}, // It has the entitlements.
	{"internal/sim/state/planted.go", "internal/lobby", true},
	{"internal/sim/state/planted.go", "internal/planted", true}, // A new package that both could use.
	{"internal/billing/planted.go", "internal/sim/kernel", true},
	{"internal/billing/paypal/planted.go", "internal/sim/world", true},
	{"internal/billing/billingtest/planted.go", "internal/sim/state", true},
	{"internal/billing/planted_test.go", "internal/sim/kernel", true},
	{"internal/billing/planted.go", "internal/match", true},
	{"internal/billing/planted.go", "internal/lobby", true},
	{"internal/billing/planted.go", "internal/planted", true},
	{"internal/match/planted.go", "internal/billing", true},
	{"internal/match/ruleset/planted.go", "internal/billing", true},
	{"internal/gateway/planted.go", "internal/billing", true},
	{"internal/bots/driver/planted.go", "internal/billing", true},
	{"internal/mcpserver/planted.go", "internal/billing", true}, // cmd/gameserver tells it who has agent access.
	{"internal/content/planted.go", "internal/billing", true},
	{"internal/store/planted.go", "internal/billing", true},
	{"internal/httpapi/planted.go", "internal/billing", true},
	{"cmd/replay/planted.go", "internal/billing", true},

	{"internal/lobby/planted.go", "internal/billing", false},
	{"internal/lobby/planted.go", "internal/sim/kernel", false},
	{"cmd/gameserver/planted.go", "internal/billing/paypal", false},
	{"internal/httpapi/planted_test.go", "internal/billing", false},
	{"internal/mcpserver/planted.go", "internal/store", false},
	{"internal/billing/planted_test.go", "internal/httpapi", false},
	{"internal/billing/paypal/planted.go", "internal/store", false},
	{"internal/sim/state/planted.go", "internal/content", false},
	{"internal/sim/state/planted_test.go", "internal/match", false},
	{"internal/sim/state/planted_test.go", "internal/store", false},
}

func TestPlantedImports(t *testing.T) {
	t.Parallel()
	all := readImports(t)
	with := func(file, imported string) []string {
		planted := imports{maps.Clone(all.code), maps.Clone(all.tests)}
		planted.add(file, imported)
		return planted.problems()
	}
	for _, p := range planted {
		problems := with(p.file, p.imports)
		if (len(problems) > 0) != p.refused {
			t.Errorf("%s imports %s: refused is %t, want %t: %q", p.file, p.imports, !p.refused, p.refused, problems)
		}
	}
	// What the linter cannot see: each of these files may import that package, but not what comes along with it.
	for _, c := range []struct{ file, imports, want string }{
		{"internal/match/planted.go", "internal/lobby", "internal/match imports internal/lobby imports internal/billing: "},
		{"internal/gateway/planted.go", "internal/httpapi", "internal/gateway imports internal/httpapi imports internal/lobby imports internal/billing: "},
		{"internal/content/planted.go", "internal/store", "internal/sim/state imports internal/content imports internal/store: "},
		{"internal/auth/planted.go", "internal/match", "internal/billing imports internal/auth imports internal/match: "},
		{"internal/sim/state/planted_test.go", "internal/lobby", "internal/sim/state imports internal/lobby imports internal/billing: "},
	} {
		problems := with(c.file, c.imports)
		if !slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, c.want) }) {
			t.Errorf("%s imports %s: %q is missing in %q", c.file, c.imports, c.want, problems)
		}
	}
}

// The store has the SQL of matches and that of payments, so whoever has it could look up who pays without importing billing.
// That is why the rest of the program must not call its methods for payments, and no other SQL may read these tables.
func TestOnlyBillingReadsPayments(t *testing.T) {
	t.Parallel()
	const store = "internal/store/"
	files := []string{store + "billing_events.go", store + "checkouts.go", store + "entitlements.go"}
	// The export and the deletion of an account are about its payments too.
	mayQuery := append([]string{store + "accounts.go"}, files...)
	tables := regexp.MustCompile(`\b(entitlements|checkouts|billing_events|subscriptions|purchases)\b`)

	methods := map[string]bool{}
	calls := map[string][]string{} // By method, the files outside billing and the store that use something of that name.
	queries := map[string]bool{}
	goFiles(t, parser.SkipObjectResolution, func(name string, file *ast.File) {
		if strings.HasSuffix(name, "_test.go") {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if slices.Contains(files, name) && n.Recv != nil && n.Name.IsExported() {
					methods[n.Name.Name] = true
				}
			case *ast.SelectorExpr:
				if !within(path.Dir(name), "internal/billing", "internal/store", "internal/sim") { // The simulation has no store.
					calls[n.Sel.Name] = append(calls[n.Sel.Name], name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && within(path.Dir(name), "internal/store") && tables.MatchString(n.Value) {
					queries[name] = true
				}
			}
			return true
		})
	})
	if len(methods) < 10 || !methods["HasEntitlement"] {
		t.Errorf("the methods for payments are %v", methods)
	}
	for method := range methods {
		if len(calls[method]) > 0 {
			t.Errorf("%v use Store.%s, which is only for billing. If it is another method, give it another name", calls[method], method)
		}
	}
	if got := slices.Sorted(maps.Keys(queries)); !slices.Equal(got, mayQuery) {
		t.Errorf("tables of payments are in the SQL of %v, want only %v", got, mayQuery)
	}
}
