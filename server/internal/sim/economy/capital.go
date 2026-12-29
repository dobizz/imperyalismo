package economy

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A nation can move its capital to another of its provinces, also after it has lost the old one. The rules are in "Moving
// the capital" in docs/design/gameplay.md. Until the move ends nothing else changes. Then the world has another capital,
// and connections, distances, trade, supply and sieges follow from that.

// relocation is the order of a nation to move its capital. The zero value is none.
type relocation struct {
	to world.ProvinceID
	// done is the number of economy ticks of work so far.
	done int64
	// escrow is the ID of the construction account that holds the cost, or 0 if it is not paid yet.
	escrow uint32
}

// CapitalMoveCost returns what moving a capital costs and how many economy ticks it takes. [New] checks the numbers.
func CapitalMoveCost(set *content.Set) (cost []Amount, ticks int64) {
	reader := balanceReader{set: set}
	money, ticks := reader.capitalMove()
	return []Amount{{money.asset, money.amount}}, ticks
}

func (r *balanceReader) capitalMove() (cost amount, ticks int64) {
	return amount{Money, kernel.Quantity(r.number("capital_move_money", 1, largeNumber))}, r.number("capital_move_ticks", 1, largeNumber)
}

// MoveCapital orders the move of the capital of a nation to a province.
//
// The result is InvalidTarget if a move is ordered already, or the province is the capital, is not the nation's or is
// occupied.
func (e *Economy) MoveCapital(w *world.World, id world.NationID, to world.ProvinceID) kernel.Result {
	n := e.nation(id)
	nation, _ := w.Nation(id)
	if n == nil || n.move.to != 0 || nation.Capital == to || !holds(w, id, to) {
		return kernel.InvalidTarget
	}
	n.move = relocation{to: to}
	e.revision++
	return kernel.Accepted
}

// holds reports whether a nation owns a land province that nobody occupies.
func holds(w *world.World, id world.NationID, province world.ProvinceID) bool {
	at, ok := w.Province(province)
	return ok && !at.Sea && at.Owner == id && at.Occupier == 0
}

// MovingCapital returns where the capital of a nation is moving, or 0.
func (e *Economy) MovingCapital(id world.NationID) world.ProvinceID {
	if n := e.nation(id); n != nil {
		return n.move.to
	}
	return 0
}

// CancelCapitalMove ends the move of a nation, if there is one. The nation gets back the part of the cost for the work
// that is not done, rounded down.
func (e *Economy) CancelCapitalMove(l *Ledger, id world.NationID) error {
	n := e.nation(id)
	if n == nil || n.move.to == 0 {
		return nil
	}
	e.revision++
	if n.move.escrow != 0 {
		b := &e.rules.balance
		if err := refundPart(l, id, n.move.escrow, []amount{b.moveCost}, n.move.done, b.moveTicks); err != nil {
			return fmt.Errorf("cancel the move of the capital of nation %d: %w", id, err)
		}
	}
	n.move = relocation{}
	return nil
}

// DropLostMoves cancels the moves to provinces that their nations do not hold any more. Call it after every step that can
// occupy a province. [Economy.HandOver] does the same for one that changes hands.
func (e *Economy) DropLostMoves(w *world.World, l *Ledger) error {
	for i := range e.nations {
		if n := &e.nations[i]; n.move.to != 0 && !holds(w, n.id, n.move.to) {
			if err := e.CancelCapitalMove(l, n.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// relocate does one economy tick of work on the move of every capital. Like a building, a move sets its whole cost aside
// first, waits until the nation has it, and rests while the nation is insolvent.
func (e *Economy) relocate(w *world.World, l *Ledger) error {
	if err := e.DropLostMoves(w, l); err != nil {
		return err
	}
	cost, ticks := e.rules.balance.moveCost, e.rules.balance.moveTicks
	for i := range e.nations {
		n := &e.nations[i]
		if n.move.to == 0 || n.stage() >= Insolvent {
			continue
		}
		if n.move.escrow == 0 {
			if l.Balance(NationAccount(n.id), cost.asset) < cost.amount {
				continue
			}
			e.lastEscrow++
			n.move.escrow = e.lastEscrow
			if err := l.Move(Transfer{NationAccount(n.id), ConstructionAccount(n.move.escrow), cost.asset, cost.amount, Escrow}); err != nil {
				return err
			}
		}
		if n.move.done++; n.move.done < ticks {
			continue
		}
		if err := l.Move(Transfer{ConstructionAccount(n.move.escrow), Outside, cost.asset, cost.amount, Construction}); err != nil {
			return err
		}
		if err := w.SetCapital(n.id, n.move.to); err != nil {
			return err
		}
		n.move = relocation{}
	}
	return nil
}

// MoveReport describes the move of the capital to a province, for its nation.
type MoveReport struct {
	// Ordered is set while a move there is under way or waits. Done and Time are economy ticks.
	Ordered    bool
	Done, Time int64
	Wait       Wait
	Missing    []Amount // What the nation lacks, if Wait is WaitForGoods.
}

func (e *Economy) reportMove(l *Ledger, n *nation, id world.ProvinceID, rests Wait) MoveReport {
	if n.move.to != id {
		return MoveReport{}
	}
	r := MoveReport{Ordered: true, Done: n.move.done, Time: e.rules.balance.moveTicks, Wait: rests}
	if rests == NoWait && n.move.escrow == 0 {
		r.Missing = missing(l, n.id, []amount{e.rules.balance.moveCost})
		r.Wait = waitFor(r.Missing)
	}
	return r
}

// StateMoves codes the moves of capitals, which version 20 of snapshots added.
func (e *Economy) StateMoves(c *kernel.Coder) {
	for i := range e.nations {
		move := &e.nations[i].move
		kernel.CodeInt(c, &move.to)
		kernel.CodeInt(c, &move.done)
		kernel.CodeInt(c, &move.escrow)
	}
}

func (e *Economy) validateMove(w *world.World, l *Ledger, n *nation, paid map[uint32]bool) error {
	m := n.move
	if m.to == 0 {
		if m != (relocation{}) {
			return errors.New("work on a move of the capital that nobody ordered")
		}
		return nil
	}
	if at, ok := w.Province(m.to); !ok || at.Sea || n.gone {
		return errors.New("a move of the capital that nobody can have ordered")
	}
	if m.done < 0 || m.done >= e.rules.balance.moveTicks || m.escrow == 0 && m.done != 0 {
		return errors.New("a move of the capital with impossible progress")
	}
	if m.escrow == 0 {
		return nil
	}
	if paid[m.escrow] || m.escrow > e.lastEscrow {
		return errors.New("a move of the capital with a wrong account")
	}
	paid[m.escrow] = true
	return checkHeld(l, m.escrow, []amount{e.rules.balance.moveCost})
}
