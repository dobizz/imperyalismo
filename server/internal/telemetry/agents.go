package telemetry

import "github.com/prometheus/client_golang/prometheus"

// Agents are the metrics of the AI agents of players. No label tells of a player, a match or an agent.
type Agents struct {
	calls   *prometheus.CounterVec
	refused *prometheus.CounterVec
	dropped prometheus.Counter
}

// Agents registers the metrics of agents. Call it once.
func (m *Metrics) Agents() *Agents {
	x := &Agents{
		calls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_calls_total",
			Help: "Calls of the tools for AI agents, by tool and by what became of them. Those with limited_ hit a rate limit.",
		}, []string{"tool", "outcome"}),
		refused: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_requests_refused_total",
			Help: "Requests of AI agents that were refused as a whole, by the code of the answer.",
		}, []string{"code"}),
		dropped: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "agent_calls_not_logged_total",
			Help: "Calls of AI agents that are missing in the log for their players, because the database did not take it in time.",
		}),
	}
	m.registry.MustRegister(x.calls, x.refused, x.dropped)
	return x
}

// Called counts a call of a tool. Both must be names of a fixed list.
func (x *Agents) Called(tool, outcome string) { x.calls.WithLabelValues(tool, outcome).Inc() }

// Refused counts a request that was refused as a whole.
func (x *Agents) Refused(code string) { x.refused.WithLabelValues(code).Inc() }

// Dropped counts calls that are missing in the log.
func (x *Agents) Dropped(calls int) { x.dropped.Add(float64(calls)) }
