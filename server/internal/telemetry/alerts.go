package telemetry

import "github.com/prometheus/client_golang/prometheus"

// Alerts are the metrics of the alerts that this server sends. None of them says to whom or about which match.
type Alerts struct {
	messages, events *prometheus.CounterVec
}

// Alerts registers the metrics of alerts. Call it once.
func (m *Metrics) Alerts() *Alerts {
	counter := func(name, help string) *prometheus.CounterVec {
		c := prometheus.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, []string{"channel", "outcome"})
		m.registry.MustRegister(c)
		return c
	}
	a := &Alerts{
		messages: counter("alert_messages_total", "Messages with alerts, by channel and by whether they were sent or failed."),
		events: counter("alert_events_total",
			"Events that got no message of their own, by channel: grouped into the message of another, or dropped because nobody needs to hear of them any more."),
	}
	for _, outcome := range []string{"sent", "failed"} { // So that a rate can be worked out from the first one on.
		a.messages.WithLabelValues("email", outcome)
	}
	for _, outcome := range []string{"grouped", "dropped"} {
		a.events.WithLabelValues("email", outcome)
	}
	return a
}

// EmailSent counts an email about so many events.
func (a *Alerts) EmailSent(events int64) {
	a.messages.WithLabelValues("email", "sent").Inc()
	a.events.WithLabelValues("email", "grouped").Add(float64(max(0, events-1)))
}

// EmailFailed counts an email that did not go out.
func (a *Alerts) EmailFailed() { a.messages.WithLabelValues("email", "failed").Inc() }

// EmailDropped counts events that waited for an email and will get none.
func (a *Alerts) EmailDropped(events int64) {
	a.events.WithLabelValues("email", "dropped").Add(float64(max(0, events)))
}
