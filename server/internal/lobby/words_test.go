package lobby

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The store tells players what they pay for. These numbers must be the ones that hold.
func TestTheStorePromisesWhatHolds(t *testing.T) {
	t.Parallel()
	words, err := os.ReadFile("../../../web/src/features/store/words.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]int{
		"FREE_MATCHES": freeMatches, "PREMIUM_MATCHES": premiumMatches, "FREE_HISTORY_DAYS": int(freeHistory / (24 * time.Hour)),
	} {
		if line := fmt.Sprintf("export const %s = %d;\n", name, value); !strings.Contains(string(words), line) {
			t.Errorf("the store does not say %s", line)
		}
	}
}
