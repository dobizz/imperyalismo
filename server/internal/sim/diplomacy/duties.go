package diplomacy

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrDuties reports notices and calls that do not fit the wars and treaties.
var ErrDuties = errors.New("invalid notices or calls")

// Notice is a war that will start by itself.
type Notice struct {
	// Nation will be the aggressor, and Other the defender.
	Nation, Other world.NationID
	Start         kernel.Tick
	// Declared says that the nation declared it by itself, and callers has a bit for each nation whose call against
	// Other it joined with it. At least one of the two is there.
	Declared bool
	callers  uint64
}

// Defends reports whether the war is in defence of a partner that called.
func (n Notice) Defends() bool { return n.callers != 0 }

func compareNotices(a, b Notice) int {
	return cmp.Or(cmp.Compare(a.Nation, b.Nation), cmp.Compare(a.Other, b.Other))
}

// Call asks a nation to join the war of its partner.
type Call struct {
	// Caller is at war with Enemy, and has a pact with Called or is its vassal.
	Caller, Called, Enemy world.NationID
	// Until is when silence becomes a refusal.
	Until kernel.Tick
	// Binding says that a refusal has a price. It does not change after the call, or a nation could free itself by a
	// pact with the enemy.
	Binding bool
}

func compareCalls(a, b Call) int {
	return cmp.Or(cmp.Compare(a.Called, b.Called), cmp.Compare(a.Caller, b.Caller), cmp.Compare(a.Enemy, b.Enemy))
}

// Duties holds the notices of war and the open calls to arms. Both follow from pacts and wars, so whoever changes
// those calls [Duties.Settle]. It is not safe for concurrent use.
type Duties struct {
	answer   kernel.Tick
	notices  []Notice // By nation and other.
	calls    []Call   // By called, caller and enemy.
	revision uint64
}

// NewDuties returns no notices and no calls, with the rules in the balance numbers of the content.
func NewDuties(set *content.Set) (*Duties, error) {
	r := reader{set: set}
	return &Duties{answer: r.positiveHours("call_answer_hours")}, errors.Join(r.problems...)
}

// positiveHours reads a time in hours.
func (r *reader) positiveHours(key string) kernel.Tick {
	const mostHours = 100_000 // Far longer than a match.
	known := len(r.problems)
	n := r.number(key)
	if len(r.problems) == known && (n < 1 || n > mostHours) {
		r.problems = append(r.problems, fmt.Errorf("%w: %s must be from 1 to %d", ErrBalance, key, mostHours))
	}
	return hours(n)
}

// Revision changes whenever a notice or a call does. It is not part of the state.
func (d *Duties) Revision() uint64 { return d.revision }

// Notified reports whether a nation has given notice of war to another.
func (d *Duties) Notified(nation, other world.NationID) bool {
	_, ok := slices.BinarySearchFunc(d.notices, Notice{Nation: nation, Other: other}, compareNotices)
	return ok
}

// Notify records that a nation gives notice of a war that starts at a tick. The caller is the partner that
// the nation joins, or 0 if it declares war by itself. If the notice is there already, it keeps its time.
func (d *Duties) Notify(nation, other world.NationID, start kernel.Tick, caller world.NationID) {
	n := Notice{Nation: nation, Other: other, Start: start}
	i, ok := slices.BinarySearchFunc(d.notices, n, compareNotices)
	if !ok {
		d.notices = slices.Insert(d.notices, i, n)
	}
	if caller == 0 {
		d.notices[i].Declared = true
	} else {
		d.notices[i].callers |= 1 << caller
	}
	d.revision++
}

// DueNotice removes and returns the first notice whose war starts at a tick or before.
func (d *Duties) DueNotice(tick kernel.Tick) (Notice, bool) {
	i := slices.IndexFunc(d.notices, func(n Notice) bool { return tick >= n.Start })
	if i < 0 {
		return Notice{}, false
	}
	n := d.notices[i]
	d.notices = slices.Delete(d.notices, i, i+1)
	d.revision++
	return n, true
}

// Call asks a nation to join a war.
func (d *Duties) Call(tick kernel.Tick, caller, called, enemy world.NationID, binding bool) {
	call := Call{caller, called, enemy, tick + d.answer, binding}
	if i, ok := slices.BinarySearchFunc(d.calls, call, compareCalls); !ok {
		d.calls = slices.Insert(d.calls, i, call)
		d.revision++
	}
}

// Called reports whether there is an open call.
func (d *Duties) Called(caller, called, enemy world.NationID) bool {
	_, ok := slices.BinarySearchFunc(d.calls, Call{Caller: caller, Called: called, Enemy: enemy}, compareCalls)
	return ok
}

// Take removes and returns an open call, for its answer.
func (d *Duties) Take(caller, called, enemy world.NationID) (Call, bool) {
	i, ok := slices.BinarySearchFunc(d.calls, Call{Caller: caller, Called: called, Enemy: enemy}, compareCalls)
	if !ok {
		return Call{}, false
	}
	return d.takeAt(i), true
}

// DueCall removes and returns the first call that nobody has answered in time.
func (d *Duties) DueCall(tick kernel.Tick) (Call, bool) {
	i := slices.IndexFunc(d.calls, func(c Call) bool { return tick >= c.Until })
	if i < 0 {
		return Call{}, false
	}
	return d.takeAt(i), true
}

func (d *Duties) takeAt(i int) Call {
	c := d.calls[i]
	d.calls = slices.Delete(d.calls, i, i+1)
	d.revision++
	return c
}

// Settle drops the notices and calls that have lost their ground, at no cost to anybody:
//   - a notice, once the two have a pact again, are at war or have a truce, the nation is a vassal, or when it was given only for partners
//     that all have peace with the other nation now;
//   - a call, once the caller has peace with the enemy, the pact or vassalage with the caller is gone, or the called nation is at
//     war with the enemy anyway.
func (d *Duties) Settle(tick kernel.Tick, wars *Wars, treaties *Treaties) {
	notices, calls := len(d.notices), len(d.calls)
	d.notices = slices.DeleteFunc(d.notices, func(n Notice) bool {
		return wars.MayDeclare(tick, n.Nation, n.Other) != nil || !n.grounded(wars, treaties)
	})
	for i := range d.notices {
		n := &d.notices[i]
		n.callers &= wars.foesOf(n.Other)
	}
	d.calls = slices.DeleteFunc(d.calls, func(c Call) bool { return !c.grounded(wars, treaties) })
	if len(d.notices) != notices || len(d.calls) != calls {
		d.revision++
	}
}

// Forget drops the notices and calls that a nation which is gone has a part in, at no cost to anybody.
func (d *Duties) Forget(nation world.NationID) {
	d.notices = slices.DeleteFunc(d.notices, func(n Notice) bool { return n.Nation == nation || n.Other == nation })
	d.calls = slices.DeleteFunc(d.calls, func(c Call) bool {
		return c.Caller == nation || c.Called == nation || c.Enemy == nation
	})
	d.revision++
}

// grounded reports whether a notice still stands, apart from truces.
func (n Notice) grounded(wars *Wars, treaties *Treaties) bool {
	return !wars.AtWar(n.Nation, n.Other) && treaties.Pact(n.Nation, n.Other) == NoPact &&
		treaties.Overlord(n.Nation) == 0 &&
		(n.Declared || n.callers&wars.foesOf(n.Other) != 0)
}

func (c Call) grounded(wars *Wars, treaties *Treaties) bool {
	i, war := wars.war(c.Caller, c.Enemy)
	if !war || wars.AtWar(c.Called, c.Enemy) {
		return false
	}
	return treaties.Answers(c.Caller, c.Called, wars.wars[i].Aggressor == c.Caller)
}

// Summons returns the least pact by which a nation calls another to a war, which depends on whether it started it.
func Summons(aggressor bool) PactLevel {
	if aggressor {
		return PactAlliance
	}
	return PactDefensive
}

// foesOf returns a bit for each nation at war with a nation of the match.
func (x *Wars) foesOf(n world.NationID) uint64 { return x.foes[n-1] }

// Notices returns the notices that a nation has received and given.
func (d *Duties) Notices(nation world.NationID) []Notice {
	var list []Notice
	for _, n := range d.notices {
		if n.Nation == nation || n.Other == nation {
			list = append(list, n)
		}
	}
	return list
}

// Calls returns the open calls that a nation has received and sent.
func (d *Duties) Calls(nation world.NationID) []Call {
	var list []Call
	for _, c := range d.calls {
		if c.Called == nation || c.Caller == nation {
			list = append(list, c)
		}
	}
	return list
}

// State implements [kernel.Stateful]. When reading, call [Duties.Validate] once the wars and treaties are there too.
func (d *Duties) State(c *kernel.Coder) {
	kernel.CodeList(c, &d.notices, func(c *kernel.Coder, n *Notice) {
		kernel.CodeInt(c, &n.Nation)
		kernel.CodeInt(c, &n.Other)
		kernel.CodeInt(c, &n.Start)
		c.Bool(&n.Declared)
		kernel.CodeInt(c, &n.callers)
	})
	kernel.CodeList(c, &d.calls, func(c *kernel.Coder, x *Call) {
		kernel.CodeInt(c, &x.Caller)
		kernel.CodeInt(c, &x.Called)
		kernel.CodeInt(c, &x.Enemy)
		kernel.CodeInt(c, &x.Until)
		c.Bool(&x.Binding)
	})
}

// Validate checks what was read against the wars and treaties. The error wraps ErrDuties.
func (d *Duties) Validate(wars *Wars, treaties *Treaties) error {
	for i, n := range d.notices {
		if !wars.has(n.Nation) || !wars.has(n.Other) || n.Nation == n.Other || n.Start <= 0 ||
			i > 0 && compareNotices(d.notices[i-1], n) >= 0 ||
			!n.grounded(wars, treaties) || n.callers&^wars.foesOf(n.Other) != 0 {
			return fmt.Errorf("%w: a notice", ErrDuties)
		}
	}
	for i, c := range d.calls {
		if !wars.has(c.Called) || c.Called == c.Enemy || c.Called == c.Caller || c.Until <= 0 ||
			i > 0 && compareCalls(d.calls[i-1], c) >= 0 || !c.grounded(wars, treaties) {
			return fmt.Errorf("%w: a call", ErrDuties)
		}
	}
	return nil
}
