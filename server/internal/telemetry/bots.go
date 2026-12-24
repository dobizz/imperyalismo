package telemetry

import "github.com/prometheus/client_golang/prometheus"

// Bots are the metrics of the computer players. None of them says in which match or for which nation.
type Bots struct {
	// Running is how many bots run on this server.
	Running prometheus.Gauge
	// Decisions counts how often a bot started to decide, Late the answers that came after their time, and
	// Panics the brains that crashed.
	Decisions, Late, Panics prometheus.Counter
	// Refused counts commands of bots that did not run as they were given.
	Refused prometheus.Counter
	// Seconds is how long brains take to decide.
	Seconds prometheus.Histogram
}

// Bots registers the metrics of the computer players. Call it once.
func (m *Metrics) Bots() *Bots {
	counter := func(name, help string) prometheus.Counter {
		c := prometheus.NewCounter(prometheus.CounterOpts{Name: name, Help: help})
		m.registry.MustRegister(c)
		return c
	}
	b := &Bots{
		Running:   prometheus.NewGauge(prometheus.GaugeOpts{Name: "bots_running", Help: "Computer players that run."}),
		Decisions: counter("bot_decisions_total", "Decisions that computer players started."),
		Late:      counter("bot_late_decisions_total", "Decisions thrown away because they took too long."),
		Panics:    counter("bot_panics_total", "Decisions that crashed."),
		Refused:   counter("bot_refused_commands_total", "Commands of computer players that did not run."),
		Seconds: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "bot_decision_seconds", Help: "Time taken by computer players to decide.", Buckets: prometheus.DefBuckets,
		}),
	}
	m.registry.MustRegister(b.Running, b.Seconds)
	return b
}
