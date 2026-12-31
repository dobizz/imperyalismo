package store

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The guide for players has the numbers of the grants and questions of agents as they are here.
func TestTheGuideHasTheNumbersOfAgents(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../../docs/guides/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{
		fmt.Sprintf("At most %d agents can play for you in one match.", MaxAgents),
		fmt.Sprintf("allow, change or resume agents %d times in 24 hours", maxAgentChanges),
		fmt.Sprintf("At most %d such questions can wait at once, and an agent can ask %d in 24 hours", MaxWaiting, maxRequests),
		fmt.Sprintf("You have %g hours.", requestLasts.Hours()),
		fmt.Sprintf("Entries go after %[1]d days, or %[1]d days after the end of the match.", keptAfterEnd/(24*time.Hour)),
	} {
		if !strings.Contains(string(text), words) {
			t.Errorf("the guide does not say %q", words)
		}
	}
}
