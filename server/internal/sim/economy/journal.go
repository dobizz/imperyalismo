package economy

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Flow is how much of an asset one nation gained and lost for a reason within a minute.
type Flow struct {
	Asset        Asset
	Reason       Reason
	Gained, Lost kernel.Quantity
}

// journal lists what went into and out of the accounts of nations, in ascending order. Only what moved has
// a posting.
type journal []posting

type posting struct {
	nation       world.NationID
	column       uint16 // The position of the asset in Ledger.assets.
	reason       Reason
	gained, lost kernel.Quantity
}

func (p posting) compare(q posting) int {
	return cmp.Compare(p.key(), q.key())
}

// key puts the nation, the column and the reason into one number, because every move looks for its posting.
func (p posting) key() uint64 {
	return uint64(p.nation)<<32 | uint64(p.column)<<8 | uint64(p.reason)
}

// add changes the posting of a nation. The amounts are below zero to undo a move.
func (j *journal) add(change posting) error {
	i, ok := slices.BinarySearchFunc(*j, change.key(), func(p posting, key uint64) int { return cmp.Compare(p.key(), key) })
	if !ok {
		*j = slices.Insert(*j, i, change)
		return nil
	}
	p := &(*j)[i]
	gained, err := p.gained.Add(change.gained)
	if err != nil {
		return err
	}
	lost, err := p.lost.Add(change.lost)
	if err != nil {
		return err
	}
	if p.gained, p.lost = gained, lost; gained == 0 && lost == 0 {
		*j = slices.Delete(*j, i, i+1)
	}
	return nil
}

// post writes a move into the journal, or takes it out again if the amount is below zero.
func (l *Ledger) post(t Transfer, column int, amount kernel.Quantity) error {
	entry := posting{column: uint16(column), reason: t.Reason} //nolint:gosec // There are a few dozen goods.
	if t.From.kind == KindNation {
		entry.nation, entry.lost = world.NationID(t.From.id), amount
		if err := l.open.add(entry); err != nil {
			return err
		}
	}
	if t.To.kind == KindNation {
		entry.nation, entry.gained, entry.lost = world.NationID(t.To.id), amount, 0
		if err := l.open.add(entry); err != nil {
			if t.From.kind == KindNation {
				entry.nation, entry.gained, entry.lost = world.NationID(t.From.id), 0, -amount
				_ = l.open.add(entry) // It was added above, so it can be taken out.
			}
			return err
		}
	}
	return nil
}

// closeMinute ends the minute that [Ledger.LastFlows] is about. The economy tick calls it when it is done.
func (l *Ledger) closeMinute() {
	l.closed, l.open = l.open, l.closed[:0]
	l.revision++
}

// LastFlows returns everything that went into and out of the account of a nation in the minute that ended
// with the last economy tick, by asset and then by reason. Its sum is exactly how the account changed in that
// time. What happened since then is not in it.
func (l *Ledger) LastFlows(nation world.NationID) []Flow {
	start, _ := slices.BinarySearchFunc(l.closed, posting{nation: nation}, posting.compare)
	var flows []Flow
	for _, p := range l.closed[start:] {
		if p.nation != nation {
			break
		}
		flows = append(flows, Flow{l.assets[p.column], p.reason, p.gained, p.lost})
	}
	return flows
}

// Revision changes whenever anything in the ledger does. It is not part of the state.
func (l *Ledger) Revision() uint64 { return l.revision }

// StateFlows codes the flows of the last minute and of the one that is under way. They are apart from
// [Ledger.AppendBinary], because they depend on how the balances came about. Read the balances first. The
// function says whether a nation exists.
func (l *Ledger) StateFlows(c *kernel.Coder, exists func(world.NationID) bool) {
	l.closed.state(c)
	l.open.state(c)
	if !c.Reading() || c.Err() != nil {
		return
	}
	for _, j := range []journal{l.closed, l.open} {
		for i, p := range j {
			if i > 0 && j[i-1].compare(p) >= 0 {
				c.Fail("the flows of nations are out of order")
				return
			}
			if !exists(p.nation) || !l.possible(p) {
				c.Fail("a nation has an impossible flow")
				return
			}
		}
	}
}

func (l *Ledger) possible(p posting) bool {
	return int(p.column) < len(l.assets) && p.reason.known() &&
		p.reason.allows(l.assets[p.column] == Money) && min(p.gained, p.lost) >= 0 && max(p.gained, p.lost) > 0 &&
		(p.lost == 0 || !p.reason.IsSource()) && (p.gained == 0 || !p.reason.IsSink())
}

func (j *journal) state(c *kernel.Coder) {
	kernel.CodeList(c, (*[]posting)(j), func(c *kernel.Coder, p *posting) {
		kernel.CodeInt(c, &p.nation)
		kernel.CodeInt(c, &p.column)
		kernel.CodeInt(c, &p.reason)
		kernel.CodeInt(c, &p.gained)
		kernel.CodeInt(c, &p.lost)
	})
}
