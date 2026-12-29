package telemetry

import (
	"strings"
	"testing"
)

func TestAlertMetricsNameNobody(t *testing.T) {
	m := NewMetrics()
	a := m.Alerts()
	a.EmailSent(50)
	a.EmailSent(1)
	a.EmailFailed()
	a.EmailDropped(3)
	body := scrape(t, m)
	for _, line := range []string{
		`alert_messages_total{channel="email",outcome="sent"} 2`, `alert_messages_total{channel="email",outcome="failed"} 1`,
		`alert_events_total{channel="email",outcome="grouped"} 49`, `alert_events_total{channel="email",outcome="dropped"} 3`,
	} {
		if !strings.Contains(body, "\n"+line+"\n") {
			t.Errorf("no line %q", line)
		}
	}
}
