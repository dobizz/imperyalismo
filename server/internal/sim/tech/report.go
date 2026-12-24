package tech

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Wait is why a technology in a queue is not worked on.
type Wait uint8

// The reasons.
const (
	NoWait              Wait = iota // Work goes on in the next economy tick.
	WaitForTurn                     // It could proceed, but another one that can comes first.
	WaitForYear                     // It does not exist yet.
	WaitForPrerequisite             // The nation lacks a technology that it needs.
	WaitForGoods                    // The nation lacks the money or paper for another tick of work.
	WaitForCredit                   // The nation is insolvent.
)

// Report is what a nation may know of its own technology. It is made for package vision, which decides what
// players get.
type Report struct {
	Known []string // In key order.
	// Needed is how long every technology takes, in economy ticks.
	Needed  int64
	Queue   []QueueReport
	Unknown []UnknownReport // In key order.
}

// QueueReport describes a technology in the queue.
type QueueReport struct {
	Key  string
	Done int64 // Economy ticks of work, rounded down.
	Left Price // What the rest of the work costs at the present price.
	Wait Wait
}

// UnknownReport describes a technology that the nation does not know, whether or not it is in the queue.
type UnknownReport struct {
	Key      string
	Done     int64
	Discount int   // The percentage that contacts take off now. It does not say who they are.
	Price    Price // Of the whole technology now, with the discount.
}

// Report returns the technology of a nation. It is empty if there is no such nation.
func (t *Tech) Report(e *economy.Economy, l *economy.Ledger, tick kernel.Tick, id world.NationID) Report {
	n := t.nation(id)
	if n == nil {
		return Report{}
	}
	const step = kernel.Tick(kernel.Economy)
	r := Report{Needed: int64((t.rules.work + step - 1) / step)}
	done := func(id techID) kernel.Tick {
		if at, ok := n.progress(id); ok {
			return n.begun[at].done
		}
		return 0
	}
	for i := range t.rules.techs {
		id := techID(i) //nolint:gosec // At most the number of technologies.
		key := string(t.rules.techs[i].key)
		if n.knows(id) {
			r.Known = append(r.Known, key)
			continue
		}
		r.Unknown = append(r.Unknown, UnknownReport{
			Key: key, Done: int64(done(id) / step), Discount: int(n.discounts[id]), Price: t.price(n, id),
		})
	}
	busy := false // Something in the queue can proceed.
	for _, id := range n.queue {
		at := done(id)
		entry := QueueReport{
			Key: string(t.rules.techs[id].key), Done: int64(at / step), Left: t.price(n, id).between(at, t.rules.work, t.rules.work),
			Wait: t.obstacle(n, id, t.Year(tick)),
		}
		if entry.Wait == NoWait {
			switch {
			case busy:
				entry.Wait = WaitForTurn
			case e.Finances(l, n.id).Stage >= economy.Insolvent:
				entry.Wait = WaitForCredit
			case !affordable(l, n.id, t.price(n, id).between(at, t.next(at), t.rules.work)):
				entry.Wait = WaitForGoods
			}
			busy = true
		}
		r.Queue = append(r.Queue, entry)
	}
	return r
}
