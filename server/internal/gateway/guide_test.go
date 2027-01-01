package gateway

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The guide for players has the limits of agents as they are here.
func TestTheGuideHasTheLimitsOfAgents(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../../docs/guides/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for what, r := range map[string]rate{
		"Questions, which are all tools that only read": readRate,
		"Orders, dry runs and messages together":        actionRate,
		"Messages, which also count as orders":          agentChat,
		"Dry runs, which also count as orders":          previewRate,
		"Calls of any kind, over all your matches":      callRate,
	} {
		every := "second"
		if n := r.every.Seconds(); n != 1 {
			every = fmt.Sprintf("%g seconds", n)
		}
		if row := fmt.Sprintf("| %s | %d | every %s |\n", what, r.burst, every); !strings.Contains(string(text), row) {
			t.Errorf("the guide does not have the row %s", row)
		}
	}
	if rows := strings.Count(string(text), " | every "); rows != 5 {
		t.Errorf("the guide has %d limits, and 5 are checked", rows)
	}
}
