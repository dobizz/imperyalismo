package economy

import (
	"bytes"
	"errors"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// goodsFiles has three natural goods and a camp for each, because every good must be obtainable.
func goodsFiles(goods ...string) fstest.MapFS {
	var list, camps string
	for _, g := range goods {
		list += "- {key: " + g + ", name: G, tier: raw}\n"
		camps += "- {key: " + g + "_camp, name: C, cost: {money: 1}, build_time: 1, extracts: [{good: " + g + ", amount: 1, labour: 1}]}\n"
	}
	return fstest.MapFS{"goods/a.yaml": {Data: []byte(list)}, "buildings/a.yaml": {Data: []byte(camps)}}
}

func newLedger(t *testing.T) *Ledger {
	t.Helper()
	set, err := content.Load(goodsFiles("timber", "coal", "wool"))
	if err != nil {
		t.Fatal(err)
	}
	return NewLedger(set)
}

func mustMove(t *testing.T, l *Ledger, transfers ...Transfer) {
	t.Helper()
	if err := l.Move(transfers...); err != nil {
		t.Fatal(err)
	}
}

func encode(t *testing.T, l *Ledger) []byte {
	t.Helper()
	data, err := l.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

var (
	alice = NationAccount(1)
	bob   = NationAccount(2)
)

func TestMove(t *testing.T) {
	l := newLedger(t)
	if want := []Asset{Money, "coal", "timber", "wool"}; !slices.Equal(l.Assets(), want) {
		t.Fatalf("Assets() = %v, want %v", l.Assets(), want)
	}
	escrow, cargo := EscrowAccount(7), CargoAccount(3)
	mustMove(t, l,
		Transfer{Outside, bob, Money, 500, Endowment},
		Transfer{Outside, alice, "timber", 2000, Extraction},
		Transfer{alice, escrow, "timber", 1500, Escrow},
		Transfer{escrow, cargo, "timber", 1500, Shipment},
		Transfer{cargo, bob, "timber", 1000, Trade},
		Transfer{cargo, Outside, "timber", 500, Loss},
		Transfer{alice, Outside, "timber", 200, Construction},
	)
	if got, want := l.Accounts(), []Account{alice, bob}; !slices.Equal(got, want) {
		t.Errorf("Accounts() = %v, want %v: empty accounts must go", got, want)
	}
	if got, want := maps.Collect(l.Balances(bob)), (map[Asset]kernel.Quantity{Money: 500, "timber": 1000}); !maps.Equal(got, want) {
		t.Errorf("Balances(bob) = %v, want %v", got, want)
	}
	if got := l.Balance(alice, "timber"); got != 300 {
		t.Errorf("alice has %d timber, want 300", got)
	}
	for reason, want := range map[Reason]kernel.Quantity{Extraction: 2000, Loss: 500, Construction: 200, Trade: 0, Reason(200): 0} {
		if got := l.Flow(reason, "timber"); got != want {
			t.Errorf("Flow(%s) = %d, want %d", reason, got, want)
		}
	}
	if err := l.Check(); err != nil {
		t.Error(err)
	}
	if escrow.Kind() != KindEscrow || escrow.ID() != 7 {
		t.Errorf("escrow = %v, %d", escrow.Kind(), escrow.ID())
	}
}

func TestQueriesForNothing(t *testing.T) {
	l := newLedger(t)
	mustMove(t, l, Transfer{Outside, alice, "coal", 1, Extraction}, Transfer{Outside, alice, "wool", 1, Extraction})
	if l.Balance(bob, "coal") != 0 || l.Balance(alice, "gold") != 0 || l.Flow(Extraction, "gold") != 0 {
		t.Error("something unknown has an amount")
	}
	for range l.Balances(bob) {
		t.Error("an unknown account holds something")
	}
	for asset := range l.Balances(alice) {
		if asset != "coal" {
			t.Errorf("first asset is %s", asset)
		}
		break // Stopping early must not panic.
	}
}

func TestRefusedMoveChangesNothing(t *testing.T) {
	tests := map[string]struct {
		transfer Transfer
		want     error
	}{
		"zero":                  {Transfer{alice, bob, "coal", 0, Trade}, ErrAmount},
		"negative":              {Transfer{alice, bob, "coal", -1, Trade}, ErrAmount},
		"lowest number":         {Transfer{alice, bob, "coal", math.MinInt64, Trade}, ErrAmount},
		"unknown good":          {Transfer{alice, bob, "gold", 1, Trade}, ErrAsset},
		"no good":               {Transfer{alice, bob, "", 1, Trade}, ErrAsset},
		"nation without ID":     {Transfer{NationAccount(0), bob, "coal", 1, Trade}, ErrAccount},
		"unknown kind":          {Transfer{alice, Account{accountKindCount, 1}, "coal", 1, Trade}, ErrAccount},
		"outside with an ID":    {Transfer{Account{KindOutside, 1}, bob, "coal", 1, Extraction}, ErrAccount},
		"to itself":             {Transfer{alice, alice, "coal", 1, Trade}, ErrAccount},
		"outside to outside":    {Transfer{Outside, Outside, "coal", 1, Extraction}, ErrAccount},
		"no reason":             {Transfer{alice, bob, "coal", 1, 0}, ErrReason},
		"unknown reason":        {Transfer{alice, bob, "coal", 1, reasonCount}, ErrReason},
		"trade that creates":    {Transfer{Outside, bob, "coal", 1, Trade}, ErrReason},
		"trade that destroys":   {Transfer{alice, Outside, "coal", 1, Trade}, ErrReason},
		"source as a transfer":  {Transfer{alice, bob, "coal", 1, Extraction}, ErrReason},
		"sink as a transfer":    {Transfer{alice, bob, "coal", 1, Loss}, ErrReason},
		"sink that creates":     {Transfer{Outside, bob, "coal", 1, Loss}, ErrReason},
		"source that destroys":  {Transfer{alice, Outside, "coal", 1, Extraction}, ErrReason},
		"money from the ground": {Transfer{Outside, bob, Money, 1, Extraction}, ErrReason},
		"goods from taxes":      {Transfer{Outside, bob, "coal", 1, Taxation}, ErrReason},
		"too much":              {Transfer{alice, bob, "coal", 101, Trade}, ErrInsufficient},
		"another good":          {Transfer{alice, bob, "wool", 1, Trade}, ErrInsufficient},
		"empty account":         {Transfer{bob, alice, "coal", 1, Trade}, ErrInsufficient},
		"overflow":              {Transfer{Outside, bob, "coal", math.MaxInt64 - 99, Extraction}, kernel.ErrOverflow},
		"overflow by reasons":   {Transfer{Outside, bob, "coal", math.MaxInt64 - 99, Production}, kernel.ErrOverflow},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			l := newLedger(t)
			mustMove(t, l, Transfer{Outside, alice, "coal", 100, Extraction}, Transfer{Outside, alice, Money, 5, Taxation})
			before := encode(t, l)
			if err := l.Move(tt.transfer); !errors.Is(err, tt.want) {
				t.Errorf("Move = %v, want %v", err, tt.want)
			}
			// The same refusal after others succeeded must take them back too.
			if err := l.Move(
				Transfer{alice, bob, "coal", 100, Trade},
				Transfer{Outside, alice, "wool", 9, Production},
				Transfer{alice, Outside, Money, 5, Upkeep},
				Transfer{bob, alice, "coal", 100, Trade},
				tt.transfer,
			); err == nil && name != "another good" {
				t.Error("the group was accepted")
			} else if err == nil {
				return // The group brought in the wool that was missing.
			}
			if !bytes.Equal(encode(t, l), before) {
				t.Error("a refused move changed the ledger")
			}
		})
	}
}

func TestLargestAmount(t *testing.T) {
	l := newLedger(t)
	mustMove(t, l, Transfer{Outside, alice, "coal", math.MaxInt64, Extraction}, Transfer{alice, bob, "coal", math.MaxInt64, Trade})
	if err := l.Check(); err != nil {
		t.Error(err)
	}
	if err := l.Move(Transfer{Outside, alice, "coal", 1, Production}); !errors.Is(err, kernel.ErrOverflow) {
		t.Errorf("Move = %v, want overflow", err)
	}
}

// TestRandomTransfersConserve is the check of task P4-02. It keeps its own count of every balance.
func TestRandomTransfersConserve(t *testing.T) {
	const moves = 100_000
	random := rand.New(rand.NewPCG(4, 2)) //nolint:gosec // A fixed seed repeats the test.
	l := newLedger(t)
	assets := append(l.Assets(), "unknown")
	accounts := []Account{Outside, Outside, alice, bob, NationAccount(3), EscrowAccount(1), EscrowAccount(2), CargoAccount(1), NationAccount(0)}
	type cell struct {
		account Account
		asset   Asset
	}
	model := map[cell]kernel.Quantity{}
	total := map[Asset]kernel.Quantity{}
	accepted, refused := 0, 0
	for i := range moves {
		transfer := Transfer{
			From:   accounts[random.IntN(len(accounts))],
			To:     accounts[random.IntN(len(accounts))],
			Asset:  assets[random.IntN(len(assets))],
			Amount: kernel.Quantity(random.Int64N(1000) - 20),
			Reason: Reason(random.IntN(reasonCount + 1)), //nolint:gosec // Small.
		}
		if err := l.Move(transfer); err != nil {
			refused++
		} else {
			accepted++
			if transfer.From == Outside {
				total[transfer.Asset] += transfer.Amount
			} else {
				model[cell{transfer.From, transfer.Asset}] -= transfer.Amount
			}
			if transfer.To == Outside {
				total[transfer.Asset] -= transfer.Amount
			} else {
				model[cell{transfer.To, transfer.Asset}] += transfer.Amount
			}
		}
		if l.Balance(transfer.From, transfer.Asset) < 0 || l.Balance(transfer.To, transfer.Asset) < 0 {
			t.Fatalf("move %d (%+v) left a balance below zero", i, transfer)
		}
		if i%10 != 0 && i != moves-1 {
			continue // Nothing puts lost goods back, so a full check now and then finds them too.
		}
		if err := l.Check(); err != nil {
			t.Fatalf("after move %d (%+v): %v", i, transfer, err)
		}
	}
	if accepted < moves/20 || refused < moves/20 {
		t.Errorf("%d accepted and %d refused: the test needs plenty of both", accepted, refused)
	}
	sums := map[Asset]kernel.Quantity{}
	for c, want := range model {
		if got := l.Balance(c.account, c.asset); got != want || got < 0 {
			t.Errorf("%v holds %d %s, want %d", c.account, got, c.asset, want)
		}
		sums[c.asset] += want
	}
	if !maps.Equal(sums, total) {
		t.Errorf("totals = %v, want %v", sums, total)
	}
}

func TestCheckFindsTampering(t *testing.T) {
	for name, tt := range map[string]struct {
		tamper func(*Ledger)
		want   error
	}{
		"goods from nowhere":  {func(l *Ledger) { l.accounts[0].balances[1]++ }, ErrNotConserved},
		"lost goods":          {func(l *Ledger) { l.accounts[0].balances[1]-- }, ErrNotConserved},
		"lost account":        {func(l *Ledger) { l.accounts = l.accounts[1:] }, ErrNotConserved},
		"below zero":          {func(l *Ledger) { l.accounts[0].balances[1] -= 20; l.accounts[1].balances[1] += 20 }, ErrNotConserved},
		"negative flow":       {func(l *Ledger) { l.flows[Extraction][1] += 5; l.flows[Production][1] = -5 }, ErrNotConserved},
		"flow of a transfer":  {func(l *Ledger) { l.flows[Trade][1] = 1 }, ErrNotConserved},
		"created too much":    {func(l *Ledger) { l.flows[Production][1] = math.MaxInt64 }, kernel.ErrOverflow},
		"destroyed too much":  {func(l *Ledger) { l.flows[Loss][1], l.flows[Consumption][1] = math.MaxInt64, 1 }, kernel.ErrOverflow},
		"balances too large":  {func(l *Ledger) { l.accounts[0].balances[1] = math.MaxInt64 }, kernel.ErrOverflow},
		"nothing is tampered": {func(*Ledger) {}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLedger(t)
			mustMove(t, l, Transfer{Outside, alice, "coal", 10, Extraction}, Transfer{alice, bob, "coal", 4, Trade})
			tt.tamper(l)
			if err := l.Check(); !errors.Is(err, tt.want) {
				t.Errorf("Check() = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestReasons(t *testing.T) {
	names := map[string]bool{}
	for r := noReason + 1; r < reasonCount; r++ {
		if r.String() == "" || names[r.String()] {
			t.Errorf("reason %d has the name %q", uint8(r), r)
		}
		names[r.String()] = true
		if r.IsSource() && r.IsSink() {
			t.Errorf("%s is both a source and a sink", r)
		}
	}
	for _, r := range []Reason{0, reasonCount} {
		if r.IsSource() || r.IsSink() {
			t.Errorf("%s has an effect", r)
		}
	}
	if got := Reason(200).String(); got != "Reason(200)" {
		t.Errorf("String() = %q", got)
	}
}

func TestEncoding(t *testing.T) {
	l := newLedger(t)
	mustMove(t, l,
		Transfer{Outside, bob, "coal", 10, Extraction},
		Transfer{Outside, EscrowAccount(1), Money, 5, Endowment},
		Transfer{Outside, alice, "wool", 3, Production},
	)
	data := encode(t, l)
	restored := newLedger(t)
	if err := restored.UnmarshalBinary(data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encode(t, restored), data) {
		t.Error("the restored ledger differs")
	}
	// Both must carry on in the same way and not share memory.
	next := Transfer{bob, alice, "coal", 10, Trade}
	mustMove(t, restored, next)
	if bytes.Equal(encode(t, l), encode(t, restored)) || !bytes.Equal(encode(t, l), data) {
		t.Error("the ledgers share memory")
	}
	mustMove(t, l, next)
	if !bytes.Equal(encode(t, l), encode(t, restored)) {
		t.Error("the ledgers differ after the same move")
	}
}

func TestEncodingDoesNotDependOnHistory(t *testing.T) {
	a, b := newLedger(t), newLedger(t)
	first, second := Transfer{Outside, alice, "coal", 2, Extraction}, Transfer{Outside, bob, "coal", 2, Extraction}
	mustMove(t, a, first, second)
	mustMove(t, b, second, first, Transfer{bob, CargoAccount(1), "coal", 1, Shipment}, Transfer{CargoAccount(1), bob, "coal", 1, Shipment})
	if !bytes.Equal(encode(t, a), encode(t, b)) {
		t.Error("equal states have different encodings")
	}
}

func TestUnmarshalRejects(t *testing.T) {
	l := newLedger(t)
	mustMove(t, l, Transfer{Outside, alice, "coal", 10, Extraction}, Transfer{alice, bob, "coal", 4, Trade})
	valid := encode(t, l)
	const word = 8
	rowSize := (2 + len(l.assets)) * word
	rows := len(valid) - 2*rowSize
	put := func(offset int, value byte) func([]byte) []byte {
		return func(b []byte) []byte { b[offset] = value; return b }
	}
	for name, change := range map[string]func([]byte) []byte{
		"empty":             func([]byte) []byte { return nil },
		"cut":               func(b []byte) []byte { return b[:len(b)-1] },
		"one word short":    func(b []byte) []byte { return b[:len(b)-word] },
		"one row short":     func(b []byte) []byte { return b[:len(b)-rowSize] },
		"extra word":        func(b []byte) []byte { return append(b, make([]byte, word)...) },
		"other goods":       put(word-1, 9),
		"other reasons":     put(2*word-1, 9),
		"unknown kind":      put(rows+word-1, 9),
		"large kind":        put(rows, 1),
		"outside":           func(b []byte) []byte { b[rows+word-1], b[rows+2*word-1] = 0, 0; return b },
		"large ID":          put(rows+word, 1),
		"repeated account":  put(rows+2*word-1, 2),
		"goods out of thin": put(len(valid)-2*word-1, 9),
		"negative balance":  put(rows+3*word, 0x80),
		"empty account": func(b []byte) []byte {
			row := bytes.Clone(b[len(b)-rowSize:])
			clear(row[2*word:])
			row[2*word-1] = 9
			b[rows-1] = 3
			return append(b, row...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			target := newLedger(t)
			mustMove(t, target, Transfer{Outside, bob, "wool", 1, Extraction})
			before := encode(t, target)
			if err := target.UnmarshalBinary(change(bytes.Clone(valid))); !errors.Is(err, ErrEncoding) {
				t.Errorf("error = %v, want ErrEncoding", err)
			}
			if !bytes.Equal(encode(t, target), before) {
				t.Error("refused data changed the ledger")
			}
		})
	}
}
