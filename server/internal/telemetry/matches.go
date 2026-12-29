package telemetry

import "github.com/prometheus/client_golang/prometheus"

// Matches are the metrics of the matches that run on this server.
type Matches struct {
	mismatches prometheus.Counter
	paused     *prometheus.GaugeVec
}

// Matches registers the metrics of the matches. Call it once.
func (m *Metrics) Matches() *Matches {
	x := &Matches{
		mismatches: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "match_ledger_mismatches_total",
			Help: "How often a match was stopped because its goods, money or debts did not add up.",
		}),
		// A match has a series only after a mismatch, so there are few.
		paused: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "match_ledger_mismatch_tick",
			Help: "The tick at which the ledger of a match did not add up, until the match runs here again.",
		}, []string{"match"}),
	}
	m.registry.MustRegister(x.mismatches, x.paused)
	return x
}

// Mismatch notes that the ledger of a match did not add up at a tick.
func (x *Matches) Mismatch(match string, tick int64) {
	x.mismatches.Inc()
	x.paused.WithLabelValues(match).Set(float64(tick))
}

// Runs notes that a match runs, so that a mismatch from before is dealt with.
func (x *Matches) Runs(match string) { x.paused.DeleteLabelValues(match) }
