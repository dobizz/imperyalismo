package state

import (
	"encoding/binary"
	"errors"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// newRealMatch is a match of four nations with the commands of the protocol. Each nation has 1,000 money.
func newRealMatch(t *testing.T) *Match {
	t.Helper()
	config := fullMatch()
	config.Content = playersOnly()
	config.Seats = map[kernel.Seat]string{1: "venice", 2: "ming_china", 3: "portugal", 5: "ottoman_empire"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	for n := range m.State().World.Nations() {
		setMoney(t, m, n.ID, 1000)
	}
	return m
}

// setMoney replaces the treasury of a nation.
func setMoney(t *testing.T, m *Match, nation world.NationID, amount kernel.Quantity) {
	t.Helper()
	ledger, account := m.State().Ledger, economy.NationAccount(nation)
	for _, move := range []economy.Transfer{
		{From: account, To: economy.Outside, Amount: ledger.Balance(account, economy.Money), Reason: economy.Upkeep},
		{From: economy.Outside, To: account, Amount: amount, Reason: economy.Endowment},
	} {
		if move.Amount == 0 {
			continue
		}
		move.Asset = economy.Money
		if err := ledger.Move(move); err != nil {
			t.Fatal(err)
		}
	}
}

func treasury(m *Match, seat kernel.Seat) kernel.Quantity {
	nation, _ := m.State().Nation(seat)
	return m.State().Ledger.Balance(economy.NationAccount(nation), economy.Money)
}

// send submits a command, runs it and returns its result.
func send(t *testing.T, m *Match, seat kernel.Seat, command *pb.Command) kernel.Result {
	t.Helper()
	payload, err := proto.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	var id kernel.CommandID
	binary.BigEndian.PutUint64(id[:], uint64(m.Tick())+1) //nolint:gosec // Not negative.
	if r, err := m.Submit(seat, id, payload); err != nil || r.Result != kernel.Waiting {
		t.Fatalf("Submit() = %+v, %v", r, err)
	}
	for range kernel.MinDelay {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	outcomes := m.Outcomes()
	if len(outcomes) != 1 {
		t.Fatalf("outcomes = %+v", outcomes)
	}
	return outcomes[0].Result
}

func pays(payer pb.TreatySide, amount int64, hours uint32) *pb.TreatyTerm {
	return term(&pb.TreatyPayment{Payer: payer, Asset: &pb.TreatyPayment_Money{Money: amount}, AfterHours: hours})
}

func term(p *pb.TreatyPayment) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Payment{Payment: p}}
}

const (
	sender = pb.TreatySide_TREATY_SIDE_SENDER
	other  = pb.TreatySide_TREATY_SIDE_OTHER
)

func proposeTo(nation string, terms ...*pb.TreatyTerm) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: nation, Terms: terms}}}
}

func counterTo(nation string, number uint32, terms ...*pb.TreatyTerm) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CounterTreaty{
		CounterTreaty: &pb.CounterTreaty{Nation: nation, Number: number, Terms: terms},
	}}
}

func acceptFrom(nation string, number uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: nation, Number: number}}}
}

func closeWith(nation string, number uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CloseTreatyProposal{
		CloseTreatyProposal: &pb.CloseTreatyProposal{Nation: nation, Number: number},
	}}
}

func breakWith(nation string, number uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_BreakTreaty{BreakTreaty: &pb.BreakTreaty{Nation: nation, Number: number}}}
}

func TestTreatyCommands(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	step := func(name string, seat kernel.Seat, command *pb.Command, want kernel.Result, venice, ming kernel.Quantity) {
		t.Helper()
		if got := send(t, m, seat, command); got != want {
			t.Errorf("%s: result %d, want %d", name, got, want)
		}
		if v, c := treasury(m, 1), treasury(m, 2); v != venice || c != ming {
			t.Errorf("%s: Venice has %d and Ming %d, want %d and %d", name, v, c, venice, ming)
		}
	}
	const ok, able, target = kernel.Accepted, kernel.NotAble, kernel.InvalidTarget
	step("propose", 1, proposeTo("ming_china", pays(sender, 300, 0), pays(other, 100, 0)), ok, 700, 1000)
	step("accept as the proposer", 1, acceptFrom("ming_china", 1), target, 700, 1000)
	step("accept", 2, acceptFrom("venice", 1), ok, 800, 1200)
	step("propose too much", 1, proposeTo("ming_china", pays(sender, 801, 0)), able, 800, 1200)
	step("ask too much", 1, proposeTo("ming_china", pays(other, 99999, 0)), ok, 800, 1200)
	step("accept too much", 2, acceptFrom("venice", 2), able, 800, 1200)
	step("counter", 2, counterTo("venice", 2, pays(sender, 200, 0)), ok, 800, 1000)
	step("decline", 1, closeWith("ming_china", 3), ok, 800, 1200)
	step("propose for later", 2, proposeTo("venice", pays(sender, 200, 5)), ok, 800, 1000)
	step("sign", 1, acceptFrom("ming_china", 4), ok, 800, 1000)
	step("break", 2, breakWith("venice", 4), ok, 800, 1200)
	step("break again", 2, breakWith("venice", 4), target, 800, 1200)

	venice, _ := m.State().Nation(1)
	ming, _ := m.State().Nation(2)
	if r, _ := m.State().Relations.Reputation(ming); r != 50 {
		t.Errorf("the breaker has a reputation of %d, want 50", r)
	}
	if r, _ := m.State().Relations.Reputation(venice); r != 70 {
		t.Errorf("the other nation has a reputation of %d, want 70", r)
	}
}

// Whatever is wrong with the target, the answer is the same.
func TestTreatyTargetsLookTheSame(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	if got := send(t, m, 1, proposeTo("ming_china", pays(sender, 1, 0))); got != kernel.Accepted {
		t.Fatal(got)
	}
	coin := pays(sender, 1, 0)
	for name, command := range map[string]*pb.Command{
		"itself":                    proposeTo("portugal", coin),
		"nation outside the match":  proposeTo("england", coin),
		"nation that never existed": proposeTo("atlantis", coin),
		"no nation":                 proposeTo("", coin),
		"treaty of others":          acceptFrom("ming_china", 1),
		"missing treaty":            acceptFrom("venice", 7),
		"counter to others":         counterTo("venice", 1, coin),
		"close that of others":      closeWith("venice", 1),
		"break that of others":      breakWith("venice", 1),
	} {
		if got := send(t, m, 3, command); got != kernel.InvalidTarget {
			t.Errorf("%s: result %d, want InvalidTarget", name, got)
		}
	}
	if got := send(t, m, 2, breakWith("venice", 1)); got != kernel.InvalidTarget {
		t.Errorf("break a proposal: result %d, want InvalidTarget", got)
	}
}

func TestMalformedTreaties(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	good := func(key string, amount int64) *pb.TreatyTerm {
		return term(&pb.TreatyPayment{Payer: other, Asset: &pb.TreatyPayment_Good{Good: &pb.GoodAmount{Good: key, Amount: amount}}})
	}
	if got := send(t, m, 1, proposeTo("ming_china", good("grain", 5))); got != kernel.Accepted {
		t.Errorf("a good: result %d", got)
	}
	for name, command := range map[string]*pb.Command{
		"no terms":          proposeTo("ming_china"),
		"empty term":        proposeTo("ming_china", &pb.TreatyTerm{}),
		"no payer":          proposeTo("ming_china", pays(0, 1, 0)),
		"unknown payer":     proposeTo("ming_china", pays(9, 1, 0)),
		"no asset":          proposeTo("ming_china", term(&pb.TreatyPayment{Payer: sender})),
		"nothing":           proposeTo("ming_china", pays(sender, 0, 0)),
		"negative":          proposeTo("ming_china", pays(sender, -1, 0)),
		"too late":          proposeTo("ming_china", pays(sender, 1, 1<<31)),
		"money as a good":   proposeTo("ming_china", good("$money", 1)),
		"unknown good":      proposeTo("ming_china", good("magic", 1)),
		"no good":           proposeTo("ming_china", good("", 1)),
		"counter terms":     counterTo("ming_china", 1),
		"counter to none":   counterTo("ming_china", 0, pays(sender, 1, 0)),
		"accept none":       acceptFrom("ming_china", 0),
		"close none":        closeWith("ming_china", 0),
		"break none":        breakWith("ming_china", 0),
		"no intention":      {ClientCommandId: "x"},
		"empty proposal":    {Intention: &pb.Command_ProposeTreaty{}},
		"empty acceptation": {Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{}}},
	} {
		if got := send(t, m, 1, command); got != kernel.Malformed {
			t.Errorf("%s: result %d, want Malformed", name, got)
		}
	}
}

func TestBrokenStateStopsTreaties(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	venice, _ := m.State().Nation(1)
	broken := treatyOrder{"ming_china", 0, nil, func(*State, kernel.Tick, world.NationID, world.NationID, uint32) error {
		return errors.New("broken")
	}}
	if _, err := broken.apply(m.State(), 1, nil, venice); err == nil {
		t.Error("an unknown error is taken for a refusal")
	}
}

// Treaties are paid, and proposals end, in a match that was saved in between.
func TestTreatiesOutliveARestart(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	send(t, m, 1, proposeTo("ming_china", pays(sender, 300, 1)))
	send(t, m, 2, acceptFrom("venice", 1))
	send(t, m, 3, proposeTo("ming_china", pays(sender, 400, 0)))
	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Match{m, restored} {
		random, err := kernel.NewStream([]byte("sixteen byte seed"), "test")
		if err != nil {
			t.Fatal(err)
		}
		// Steps of an hour would take long, so the economy ticks run by themselves.
		for _, tick := range []kernel.Tick{18_300, 24*18_000 + 300} {
			if err := runTreaties(x.State(), tick, random); err != nil {
				t.Fatal(err)
			}
		}
		if a, b, c := treasury(x, 1), treasury(x, 2), treasury(x, 3); a != 700 || b != 1300 || c != 1000 {
			t.Errorf("treasuries: %d, %d and %d", a, b, c)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the matches differ")
	}
}

func TestRestoreChecksTreaties(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	send(t, m, 1, proposeTo("ming_china", pays(sender, 300, 1)))
	venice, _ := m.State().Nation(1)
	if err := m.State().Ledger.Move(economy.Transfer{
		From: economy.EscrowAccount(1<<31 + 1), To: economy.NationAccount(venice), Asset: economy.Money, Amount: 1, Reason: economy.Release,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(snapshot(t, m), playersOnly()); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("Restore() = %v, want ErrEncoding", err)
	}
}

// The view tells both nations of a treaty the same, from their own side, so its terms can be sent back as they are.
func TestTreatiesInTheView(t *testing.T) {
	t.Parallel()
	m := newRealMatch(t)
	setMoney(t, m, nationAt(t, m, 1), 1000)
	setMoney(t, m, nationAt(t, m, 2), 1000)
	first, second := keyOf(t, m, 1), keyOf(t, m, 2)
	treatiesOf := func(seat kernel.Seat) []*pb.Treaty {
		t.Helper()
		view, _ := m.View(seat)
		return view.GetTreaties().GetTreaties()
	}
	must(t, m, 1, proposeTo(second, pays(sender, 100, 0), pays(other, 50, 1)))
	received := treatiesOf(2)
	if len(received) != 1 || received[0].GetNation() != first || received[0].GetProposed() || received[0].GetLapseTick() == 0 ||
		!proto.Equal(received[0].GetClauses()[0].GetTerm(), pays(other, 100, 0)) {
		t.Fatalf("the recipient sees %v", received)
	}
	var terms []*pb.TreatyTerm
	for _, c := range received[0].GetClauses() {
		terms = append(terms, c.GetTerm())
	}
	must(t, m, 2, counterTo(first, received[0].GetNumber(), terms...))
	back := treatiesOf(1)
	if len(back) != 1 || back[0].GetNumber() != 2 || !proto.Equal(back[0].GetClauses()[0].GetTerm(), pays(sender, 100, 0)) {
		t.Fatalf("the counter-proposal is %v", back)
	}
	must(t, m, 1, acceptFrom(second, 2))
	signed := treatiesOf(2)
	if len(signed) != 1 || !signed[0].GetSigned() || !signed[0].GetClauses()[0].GetDone() || signed[0].GetClauses()[1].GetDueTick() == 0 {
		t.Errorf("in force: %v", signed)
	}
	view, _ := m.View(1)
	if len(view.GetRelations()) != 4 {
		t.Errorf("relations = %v", view.GetRelations())
	}
	must(t, m, 1, breakWith(second, 2))
	for seat, relation := range map[kernel.Seat]int32{2: -60, 3: 0} { // Everybody sees the reputation, and nobody else the relation.
		view, _ = m.View(seat)
		i := slices.IndexFunc(view.GetRelations(), func(r *pb.Relation) bool { return r.GetNation() == first })
		if r := view.GetRelations()[i]; view.GetTreaties() != nil || r.GetReputation() != 50 || r.GetRelation() != relation {
			t.Errorf("after the break, seat %d has %v and %v", seat, view.GetTreaties(), r)
		}
	}
}
