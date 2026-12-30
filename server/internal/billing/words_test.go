package billing

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The store tells players how long the grace is.
func TestTheStoreKnowsTheGrace(t *testing.T) {
	t.Parallel()
	words, err := os.ReadFile("../../../web/src/features/store/words.ts")
	if err != nil {
		t.Fatal(err)
	}
	if line := fmt.Sprintf("export const GRACE_DAYS = %d;\n", int(grace/(24*time.Hour))); !strings.Contains(string(words), line) {
		t.Errorf("the store does not say %s", line)
	}
}
