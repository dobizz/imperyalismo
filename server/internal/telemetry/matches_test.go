package telemetry

import (
	"strings"
	"testing"
)

func TestLedgerMismatchNamesMatchAndTick(t *testing.T) {
	t.Parallel()
	m := NewMetrics()
	x := m.Matches()
	want := func(line string, there bool) {
		t.Helper()
		if strings.Contains(scrape(t, m), "\n"+line+"\n") != there {
			t.Errorf("line %q is there: %t", line, !there)
		}
	}
	want("match_ledger_mismatches_total 0", true) // From the start, so that an alert sees the first one.
	want("matches_suspended 0", true)
	x.Suspended(3)
	want("matches_suspended 3", true)
	x.Mismatch("a", 600)
	x.Mismatch("b", 900)
	want("match_ledger_mismatches_total 2", true)
	want(`match_ledger_mismatch_tick{match="a"} 600`, true)
	x.Runs("a")
	x.Runs("c")
	want(`match_ledger_mismatch_tick{match="a"} 600`, false)
	want(`match_ledger_mismatch_tick{match="b"} 900`, true)
}
