package economy

import (
	"errors"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestLastFlows(t *testing.T) {
	l := newLedger(t)
	mustMove(t, l,
		Transfer{Outside, bob, "wool", 7, Extraction},
		Transfer{Outside, alice, "coal", 100, Extraction},
		Transfer{Outside, alice, "coal", 20, Extraction},
		Transfer{Outside, alice, Money, 50, Taxation},
		Transfer{alice, bob, "coal", 30, Trade},
		Transfer{bob, alice, "coal", 10, Trade},
		Transfer{alice, EscrowAccount(1), Money, 5, Escrow},
		Transfer{EscrowAccount(1), CargoAccount(1), Money, 5, Trade}, // No nation's.
	)
	if flows := l.LastFlows(1); flows != nil {
		t.Errorf("flows of a minute that is not over: %v", flows)
	}
	l.closeMinute()
	if want := []Flow{
		{Money, Taxation, 50, 0}, {Money, Escrow, 0, 5}, {"coal", Extraction, 120, 0}, {"coal", Trade, 10, 30},
	}; !slices.Equal(l.LastFlows(1), want) {
		t.Errorf("flows = %v, want %v", l.LastFlows(1), want)
	}
	if want := []Flow{{"coal", Trade, 30, 10}, {"wool", Extraction, 7, 0}}; !slices.Equal(l.LastFlows(2), want) {
		t.Errorf("flows of the other = %v, want %v", l.LastFlows(2), want)
	}
	if l.LastFlows(0) != nil || l.LastFlows(3) != nil {
		t.Error("nobody has flows")
	}
	l.closeMinute()
	if l.LastFlows(1) != nil {
		t.Error("the flows did not go away after a quiet minute")
	}
}

// A refused group of moves must leave no trace in the journal, like in the balances.
func TestRefusedMoveIsNotInTheJournal(t *testing.T) {
	most := kernel.Quantity(math.MaxInt64)
	for name, refused := range map[string][]Transfer{
		"second is refused": {{alice, bob, "coal", 100, Trade}, {alice, bob, "coal", 1, Trade}},
		"overflow":          {{Outside, bob, "coal", 5, Extraction}, {Outside, alice, "coal", most, Production}},
		"loses too much": {
			{Outside, alice, "wool", most, Extraction},
			{alice, bob, "wool", most, Trade},
			{bob, alice, "wool", most, Capture},
			{alice, bob, "wool", 1, Trade},
		},
		"gains too much": {
			{Outside, alice, "wool", most, Extraction},
			{alice, bob, "wool", most, Trade},
			{bob, EscrowAccount(1), "wool", most, Escrow},
			{EscrowAccount(1), NationAccount(3), "wool", 1, Release},
			{NationAccount(3), bob, "wool", 1, Trade},
		},
	} {
		l := newLedger(t)
		mustMove(t, l, Transfer{Outside, alice, "coal", 100, Extraction}, Transfer{Outside, alice, Money, 5, Taxation})
		before, bytes := slices.Clone(l.open), encode(t, l)
		if err := l.Move(refused...); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if !slices.Equal(l.open, before) || string(encode(t, l)) != string(bytes) {
			t.Errorf("%s: the journal is %v, want %v", name, l.open, before)
		}
	}
}

// The flows that a player sees must explain the change of every stock.
func TestFlowsAddUpToTheChange(t *testing.T) {
	g := newBusyGame(t)
	type key struct {
		nation world.NationID
		asset  Asset
	}
	stocks := func() map[key]kernel.Quantity {
		all := map[key]kernel.Quantity{}
		for n := range g.w.Nations() {
			for asset, amount := range g.l.Balances(NationAccount(n.ID)) {
				all[key{n.ID, asset}] = amount
			}
		}
		return all
	}
	nation, capital := g.home("ming_china")
	for minute := range 65 {
		before := stocks()
		if minute == 3 { // Between two economy ticks.
			g.cancel(capital, g.ids(capital)[0])
			g.give(nation, "gold", 5000)
		}
		if minute == 61 {
			g.govern(goodName)
		}
		g.run()
		for n := range g.w.Nations() {
			for _, f := range g.l.LastFlows(n.ID) {
				if f.Gained == 0 && f.Lost == 0 {
					t.Fatalf("an empty flow: %+v", f)
				}
				before[key{n.ID, f.Asset}] += f.Gained - f.Lost
			}
		}
		maps.DeleteFunc(before, func(_ key, q kernel.Quantity) bool { return q == 0 })
		if !maps.Equal(before, stocks()) {
			t.Fatalf("minute %d: the flows do not explain the stocks", minute)
		}
	}
}

func TestStartIsNoIncome(t *testing.T) {
	g := newGame(t, someSeed)
	g.run()
	for n := range g.w.Nations() {
		if slices.ContainsFunc(g.l.LastFlows(n.ID), func(f Flow) bool { return f.Reason == Endowment }) {
			t.Fatalf("%s starts with an income", n.Key)
		}
	}
}

// flowState lets a loop code only the flows.
type flowState struct{ l *Ledger }

func (s flowState) State(c *kernel.Coder) {
	s.l.StateFlows(c, func(id world.NationID) bool { return id == 1 || id == 2 })
}

func TestStateFlows(t *testing.T) {
	code := func(l *Ledger) (*Ledger, error) {
		loop, err := kernel.NewLoop([]byte(someSeed), flowState{l})
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		got := newLedger(t)
		_, err = kernel.DecodeState(data, flowState{got})
		return got, err
	}
	good := func() *Ledger {
		l := newLedger(t)
		mustMove(t, l, Transfer{Outside, alice, "coal", 100, Extraction}, Transfer{alice, bob, "coal", 30, Trade})
		l.closeMinute()
		mustMove(t, l, Transfer{bob, Outside, "coal", 30, Loss})
		return l
	}
	want := good()
	got, err := code(want)
	if err != nil || !slices.Equal(got.open, want.open) || !slices.Equal(got.closed, want.closed) || len(got.closed) != 3 {
		t.Fatalf("got %v and %v, %v", got.closed, got.open, err)
	}
	for name, damage := range map[string]func(*Ledger){
		"order":            func(l *Ledger) { slices.Reverse(l.closed) },
		"twice":            func(l *Ledger) { l.open = append(l.open, l.open[0]) },
		"no nation":        func(l *Ledger) { l.open[0].nation = 3 },
		"no good":          func(l *Ledger) { l.open[0].column = 99 },
		"no reason":        func(l *Ledger) { l.open[0].reason = 0 },
		"unknown reason":   func(l *Ledger) { l.open[0].reason = reasonCount },
		"money dug out":    func(l *Ledger) { l.closed[0].column = 0 },
		"nothing":          func(l *Ledger) { l.open[0].lost = 0 },
		"below zero":       func(l *Ledger) { l.open[0].lost = -1 },
		"source that eats": func(l *Ledger) { l.closed[0].lost = 1 },
		"sink that gives":  func(l *Ledger) { l.open[0].gained = 1 },
	} {
		l := good()
		damage(l)
		if _, err := code(l); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v, want ErrEncoding", name, err)
		}
	}
}

func TestRevisions(t *testing.T) {
	g := newGame(t, someSeed)
	nation, capital := g.home("ming_china")
	for name, act := range map[string]func(){
		"queue":  func() { g.queue(nation, capital, "port", ""); g.queue(nation, capital, "logging_camp", "") },
		"run":    g.run,
		"govern": func() { g.govern(goodName) },
		"train": func() {
			if err := g.e.Train(g.l, nation, capital, 1, 0); err != nil {
				t.Fatal(err)
			}
		},
	} {
		before := g.e.Revision()
		if act(); g.e.Revision() == before {
			t.Errorf("the economy has the same revision after %s", name)
		}
	}
	ids := g.ids(capital)
	before := g.e.Revision()
	if g.e.MoveInQueue(capital, ids[1], 0); g.e.Revision() == before {
		t.Error("the economy has the same revision after a move")
	}
	before = g.e.Revision()
	if g.cancel(capital, ids[1]); g.e.Revision() == before {
		t.Error("the economy has the same revision after a cancellation")
	}
	before = g.l.Revision()
	if g.give(nation, "gold", 1); g.l.Revision() == before {
		t.Error("the ledger has the same revision after a move")
	}
	before = g.l.Revision()
	if g.l.closeMinute(); g.l.Revision() == before {
		t.Error("the ledger has the same revision after a minute")
	}
}
