package diplomacy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// desk has treaties, wars and duties together.
type desk struct {
	*table
	wars   *Wars
	duties *Duties
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{table: newTable(t)}
	d.wars, d.duties = d.atWar(), newDuties(t)
	return d
}

func newDuties(t *testing.T) *Duties {
	t.Helper()
	set, err := gameContent()
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDuties(set)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *desk) settle(tick kernel.Tick) { d.duties.Settle(tick, d.wars, d.Treaties) }

func TestNewDutiesNeedsBalance(t *testing.T) {
	for _, value := range []int64{missing, 0, 1 << 30} {
		if _, err := NewDuties(testRules(t, map[string]int64{"call_answer_hours": value})); !errors.Is(err, ErrBalance) {
			t.Errorf("%d: %v", value, err)
		}
	}
}

func TestNotices(t *testing.T) {
	d := newDesk(t)
	x := d.duties
	x.Notify(bruno, clara, 50, 0)
	x.Notify(alice, bruno, 60, 0)
	x.Notify(alice, bruno, 99, clara) // It keeps its time.
	if !x.Notified(alice, bruno) || x.Notified(bruno, alice) {
		t.Error("the wrong ones have given notice")
	}
	if got := x.Notices(bruno); len(got) != 2 || got[0].Start != 60 || !got[0].Defends() || got[1].Defends() {
		t.Errorf("notices %v", got)
	}
	if got := x.Notices(alice); len(got) != 1 {
		t.Errorf("notices of alice %v", got)
	}
	if _, due := x.DueNotice(49); due {
		t.Error("due too early")
	}
	revision := x.Revision()
	if n, due := x.DueNotice(50); !due || n.Nation != bruno || x.Revision() == revision {
		t.Errorf("due %v, %t", n, due)
	}
	if _, due := x.DueNotice(50); due {
		t.Error("due twice")
	}
}

func TestCalls(t *testing.T) {
	d := newDesk(t)
	x := d.duties
	x.Call(1, alice, bruno, clara, true)
	x.Call(2, alice, bruno, clara, false) // Already there.
	x.Call(5, clara, alice, bruno, false)
	if got := x.Calls(bruno); len(got) != 1 || got[0] != (Call{alice, bruno, clara, 1 + 24*hour, true}) {
		t.Errorf("calls %v", got)
	}
	if got := x.Calls(alice); len(got) != 2 {
		t.Errorf("calls of alice %v", got)
	}
	if !x.Called(alice, bruno, clara) || x.Called(bruno, alice, clara) || x.Called(0, bruno, 0) {
		t.Error("the wrong ones are called")
	}
	if _, ok := x.Take(bruno, alice, clara); ok {
		t.Error("took a call that is not there")
	}
	if c, ok := x.Take(alice, bruno, clara); !ok || !c.Binding || x.Called(alice, bruno, clara) {
		t.Errorf("took %v, %t", c, ok)
	}
	if _, due := x.DueCall(5 + 24*hour - 1); due {
		t.Error("due too early")
	}
	if c, due := x.DueCall(5 + 24*hour); !due || c.Caller != clara {
		t.Errorf("due %v, %t", c, due)
	}
}

func TestSettle(t *testing.T) {
	for _, tt := range []struct {
		name    string
		prepare func(d *desk)
		change  func(d *desk)
		notices int
		calls   int
	}{
		{"a notice stands", func(d *desk) { d.duties.Notify(alice, bruno, 60, 0) }, nil, 1, 0},
		{"a new pact", func(d *desk) { d.duties.Notify(alice, bruno, 60, 0) }, func(d *desk) {
			d.signed(3, bruno, alice, NewPact(PactNonAggression, 100))
		}, 0, 0},
		{"a war", func(d *desk) { d.duties.Notify(alice, bruno, 60, 0) }, func(d *desk) {
			d.must(d.wars.Declare(3, bruno, alice, true))
		}, 0, 0},
		{"a truce", func(d *desk) { d.duties.Notify(alice, bruno, 60, 0) }, func(d *desk) {
			d.must(d.wars.Declare(3, bruno, alice, true))
			d.must(d.wars.End(3, bruno, alice))
		}, 0, 0},
		{"the war of the caller goes on", func(d *desk) {
			d.must(d.wars.Declare(1, clara, bruno, true))
			d.duties.Notify(alice, bruno, 60, clara)
		}, nil, 1, 0},
		{"the war of the caller is over", func(d *desk) {
			d.must(d.wars.Declare(1, clara, bruno, true))
			d.duties.Notify(alice, bruno, 60, clara)
		}, func(d *desk) { d.must(d.wars.End(3, bruno, clara)) }, 0, 0},
		{"but the nation had declared too", func(d *desk) {
			d.must(d.wars.Declare(1, clara, bruno, true))
			d.duties.Notify(alice, bruno, 60, 0)
			d.duties.Notify(alice, bruno, 60, clara)
		}, func(d *desk) { d.must(d.wars.End(3, bruno, clara)) }, 1, 0},
		{"a call of the defender", func(d *desk) { d.callAfter(bruno, clara, PactDefensive) }, nil, 0, 1},
		{"the pact ends", func(d *desk) { d.callAfter(bruno, clara, PactDefensive) }, func(d *desk) {
			d.must(d.Break(3, d.ledger, d.relations, alice, clara, 1))
		}, 0, 0},
		{"peace", func(d *desk) { d.callAfter(bruno, clara, PactDefensive) }, func(d *desk) {
			d.must(d.wars.End(3, bruno, clara))
		}, 0, 0},
		{"the called one attacks by itself", func(d *desk) { d.callAfter(bruno, clara, PactDefensive) }, func(d *desk) {
			d.must(d.wars.Declare(3, alice, bruno, true))
		}, 0, 0},
		{"a call of the aggressor", func(d *desk) { d.callAfter(clara, bruno, PactAlliance) }, nil, 0, 1},
		{"which a defensive pact does not carry", func(d *desk) { d.callAfter(clara, bruno, PactDefensive) }, nil, 0, 0},
	} {
		d := newDesk(t)
		tt.prepare(d)
		if tt.change != nil {
			tt.change(d)
		}
		revision, had := d.duties.Revision(), len(d.duties.notices)+len(d.duties.calls)
		d.settle(4)
		if len(d.duties.notices) != tt.notices || len(d.duties.calls) != tt.calls {
			t.Errorf("%s: %v and %v", tt.name, d.duties.notices, d.duties.calls)
		}
		if (d.duties.Revision() != revision) != (tt.notices+tt.calls != had) {
			t.Errorf("%s: the revision went from %d to %d", tt.name, revision, d.duties.Revision())
		}
		if err := d.duties.Validate(d.wars, d.Treaties); err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

// callAfter has clara call alice, with whom she has a pact, to a war between her and bruno.
func (d *desk) callAfter(aggressor, defender world.NationID, level PactLevel) {
	d.signed(0, alice, clara, NewPact(level, 100))
	d.must(d.wars.Declare(1, aggressor, defender, true))
	d.duties.Call(1, clara, alice, bruno, true)
}

func dutyBytes(t *testing.T, x *Duties) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), x)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSavedDuties(t *testing.T) {
	prepare := func() *desk {
		d := newDesk(t)
		d.callAfter(bruno, clara, PactDefensive)
		d.duties.Notify(alice, bruno, 60, clara)
		return d
	}
	d := prepare()
	encode := func() []byte { return dutyBytes(t, d.duties) }
	for _, path := range kerneltest.Unencoded(d.duties, encode, "Duties.answer", "Duties.revision") {
		t.Errorf("%s is not encoded", path)
	}
	read := newDuties(t)
	if _, err := kernel.DecodeState(encode(), read); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(read.notices, d.duties.notices) || !slices.Equal(read.calls, d.duties.calls) {
		t.Errorf("read %v and %v", read.notices, read.calls)
	}
	for name, damage := range map[string]func(*Duties){
		"notice of nobody":        func(x *Duties) { x.notices[0].Nation = 0 },
		"notice to nobody":        func(x *Duties) { x.notices[0].Other = 9 },
		"notice to oneself":       func(x *Duties) { x.notices[0].Other = alice },
		"notice before time":      func(x *Duties) { x.notices[0].Start = 0 },
		"notices twice":           func(x *Duties) { x.notices = append(x.notices, x.notices[0]) },
		"notice for no reason":    func(x *Duties) { x.notices[0].callers = 0 },
		"notice for a neutral":    func(x *Duties) { x.notices[0].callers |= 1 << alice },
		"notice to a partner":     func(x *Duties) { x.notices[0] = Notice{Nation: alice, Other: clara, Start: 9, Declared: true} },
		"call of nobody":          func(x *Duties) { x.calls[0].Caller = 0 },
		"call to nobody":          func(x *Duties) { x.calls[0].Called = 9 },
		"call against the called": func(x *Duties) { x.calls[0].Enemy = alice },
		"call to oneself":         func(x *Duties) { x.calls[0].Called = clara },
		"call without a war":      func(x *Duties) { x.calls[0].Caller = alice },
		"call before time":        func(x *Duties) { x.calls[0].Until = 0 },
		"calls twice":             func(x *Duties) { x.calls = append(x.calls, x.calls[0]) },
	} {
		d := prepare()
		if err := d.duties.Validate(d.wars, d.Treaties); err != nil {
			t.Fatal(err)
		}
		damage(d.duties)
		if err := d.duties.Validate(d.wars, d.Treaties); !errors.Is(err, ErrDuties) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhoAttacked(t *testing.T) {
	t.Parallel()
	x := &Wars{foes: make([]uint64, 3)}
	if err := x.Declare(5, 2, 1, true); err != nil {
		t.Fatal(err)
	}
	if !x.Attacked(1, 2) || x.Attacked(2, 1) || x.Attacked(1, 3) {
		t.Error("the wrong nation was attacked")
	}
}
