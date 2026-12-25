package telemetry

import (
	"strings"
	"testing"
)

func TestBotMetricsHaveNoLabels(t *testing.T) {
	m := NewMetrics()
	b := m.Bots()
	b.Running.Set(3)
	b.Decisions.Inc()
	b.Late.Inc()
	b.Panics.Inc()
	b.Refused.Add(2)
	b.Seconds.Observe(0.5)
	body := scrape(t, m)
	for _, line := range []string{
		"bots_running 3", "bot_decisions_total 1", "bot_late_decisions_total 1", "bot_panics_total 1",
		"bot_refused_commands_total 2", "bot_decision_seconds_count 1",
	} {
		if !strings.Contains(body, "\n"+line+"\n") {
			t.Errorf("no line %q", line)
		}
	}
}
