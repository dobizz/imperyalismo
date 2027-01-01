package mcpserver

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tests in this file keep the guide for players, docs/guides/mcp.md, true: what it says of tools, scopes, refusals and pages is
// compared with the server. Its other numbers are checked in internal/gateway and internal/store. The document is written from what
// the page /agents/guide shows, and web/src/features/agents/guide.test.ts fails if the two differ, so this holds for the page too.

func guide(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile("../../../docs/guides/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

var quoted = regexp.MustCompile("`([^`\n]+)`")

func allQuoted(text string) (all []string) {
	for _, m := range quoted.FindAllStringSubmatch(text, -1) {
		all = append(all, m[1])
	}
	return all
}

// The table of the guide has every tool once, with the scopes that the server wants, and no other tool.
func TestTheGuideHasEveryToolWithItsScopes(t *testing.T) {
	t.Parallel()
	w, text := newWorld(t), guide(t)
	told := map[string][]string{}
	for line := range strings.Lines(text) {
		cells := strings.Split(line, "|")
		if len(cells) != 5 || !strings.HasPrefix(cells[1], " `game:") {
			continue
		}
		scopes := allQuoted(cells[1])
		slices.Sort(scopes)
		for _, tool := range allQuoted(cells[3]) {
			if told[tool] != nil {
				t.Errorf("the guide has %s twice", tool)
			}
			told[tool] = scopes
		}
	}
	for tool, scope := range w.server.scopes {
		needs := strings.Fields(scope)
		slices.Sort(needs)
		if !slices.Equal(told[tool], needs) {
			t.Errorf("%s needs %v, and in the guide %v", tool, needs, told[tool])
		}
	}
	for tool := range told {
		if w.server.scopes[tool] == "" {
			t.Errorf("the guide has the tool %s, and the server has not", tool)
		}
	}
	for _, scope := range regexp.MustCompile(`game:[a-z]+`).FindAllString(text, -1) {
		if !slices.Contains(Scopes(), scope) {
			t.Errorf("the guide has the scope %s, and the server has not", scope)
		}
	}
}

// Every name in the guide that looks like one of a tool, an argument, a field or a result is one, also in the example for a prompt.
func TestTheGuideNamesOnlyWhatExists(t *testing.T) {
	t.Parallel()
	w, text := newWorld(t), guide(t)
	var tools []any
	for _, tool := range w.server.tools {
		tools = append(tools, tool)
	}
	schemas, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, word := range regexp.MustCompile(`[a-z_]+`).FindAllString(string(schemas), -1) {
		known[word] = true
	}
	for _, r := range refusals() {
		known[r.code] = true
	}
	names := regexp.MustCompile(`(?:^|[^\w=/-])([a-z]+(?:_[a-z]+)+_?)\b`).FindAllStringSubmatch(text, -1)
	if len(names) < 50 {
		t.Fatalf("found only %d names in the guide", len(names))
	}
	for _, m := range names {
		if name := m[1]; !known[name] && name != untrustedPrefix && name != "redirect_uri" { // The last one is Keycloak's.
			t.Errorf("the guide names %s, which does not exist", name)
		}
	}
}

func refusals() []refusal {
	return []refusal{
		foreignOrigin, noToken, badToken, noAccount, noAccess, insufficientScope([]string{ScopeChat}, nil), tooMany, tooFast, tooLarge, tooSlow, batch, tookLong, outage, internal,
	}
}

// The guide has each refusal with its status, and what agents read in the words of the server.
func TestTheGuideHasTheRefusals(t *testing.T) {
	t.Parallel()
	text := guide(t)
	want := map[string]bool{}
	for _, r := range refusals() {
		want[fmt.Sprintf("%d `%s`", r.status, r.code)] = true
	}
	for _, told := range regexp.MustCompile("[1-5][0-9]{2} `[a-z_]+`").FindAllString(text, -1) {
		if !want[told] {
			t.Errorf("the guide has the refusal %s, and the server has not", told)
		}
		delete(want, told)
	}
	for missing := range want {
		t.Errorf("the guide does not explain %s", missing)
	}
	for _, words := range []string{
		string(noGrant), string(notRunning), string(wrongCommandID), grantLacks + ScopeEconomy + ".", (&Spent{Budget: "reads"}).advice(),
	} {
		if !strings.Contains(text, "“"+words+"”") {
			t.Errorf("the guide does not have the words %q", words)
		}
	}
	for _, words := range []string{
		"`" + DefaultClient + "`", fmt.Sprintf("at most %d calls of yours are answered at the same time", maxCalls), fmt.Sprintf("More than %d calls at the same time", maxCalls),
	} {
		if !strings.Contains(text, words) {
			t.Errorf("the guide does not say %q", words)
		}
	}
}

// What the guide says of the tools that end something for good is what the server marks.
func TestTheGuideWarnsOfWhatIsDestructive(t *testing.T) {
	t.Parallel()
	var marked []string
	for name, tool := range newWorld(t).server.tools {
		if hint := tool.Annotations.DestructiveHint; hint != nil && *hint {
			marked = append(marked, name)
		}
	}
	slices.Sort(marked)
	m := regexp.MustCompile("The game marks (.+) as destructive").FindStringSubmatch(guide(t))
	if m == nil {
		t.Fatal("the guide does not say what is destructive")
	}
	told := allQuoted(m[1])
	slices.Sort(told)
	if !slices.Equal(told, marked) {
		t.Errorf("the guide says that %v are destructive, and the server marks %v", told, marked)
	}
	rule := regexp.MustCompile("- Never use (.+) unless I say so").FindStringSubmatch(guide(t))
	for _, tool := range marked {
		if rule == nil || !strings.Contains(rule[1], tool) {
			t.Errorf("the example does not hold back %s", tool)
		}
	}
}
