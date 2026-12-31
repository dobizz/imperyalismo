package telemetry

import (
	"strings"
	"testing"
)

func TestAgentMetricsNameNobody(t *testing.T) {
	m := NewMetrics()
	a := m.Agents()
	a.Called("list_units", "answered")
	a.Called("list_units", "answered")
	a.Called("declare_war", "limited_actions")
	a.Refused("too_fast")
	a.Dropped(7)
	body := scrape(t, m)
	for _, line := range []string{
		`agent_calls_total{outcome="answered",tool="list_units"} 2`, `agent_calls_total{outcome="limited_actions",tool="declare_war"} 1`,
		`agent_requests_refused_total{code="too_fast"} 1`, `agent_calls_not_logged_total 7`,
	} {
		if !strings.Contains(body, "\n"+line+"\n") {
			t.Errorf("no line %q", line)
		}
	}
}
