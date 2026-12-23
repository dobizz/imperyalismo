package economy

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Asset is something that the ledger counts: the key of a [content.Good], or [Money].
type Asset string

// Money is the asset of ducats. A thousandth of a ducat is the smallest amount. No good can have this
// key, because content keys start with a letter.
const Money Asset = "$money"

// AccountKind says what an account stands for.
type AccountKind uint8

// The kinds of account. Saved ledgers hold these numbers, so add new kinds at the end.
const (
	// KindOutside is not an account: it is where goods and money come from and go to.
	KindOutside AccountKind = iota
	// KindNation is the national stockpile and treasury.
	KindNation
	// KindEscrow holds what is set aside for one offer or treaty.
	KindEscrow
	// KindCargo holds what is under way in one shipment.
	KindCargo
	// KindConstruction holds the cost of one building under construction.
	KindConstruction
	// KindRecruitment holds the cost of one unit in training.
	KindRecruitment
	accountKindCount = iota
)

// Account holds goods and money. Compare accounts with ==. The zero value is [Outside].
type Account struct {
	kind AccountKind
	id   uint32
}

// Outside is the giver of whatever is created and the receiver of whatever is destroyed.
var Outside = Account{}

// NationAccount returns the national stockpile and treasury of a nation.
func NationAccount(id world.NationID) Account { return Account{KindNation, uint32(id)} }

// EscrowAccount returns the escrow with an ID that its owner, such as the market, gives out.
func EscrowAccount(id uint32) Account { return Account{KindEscrow, id} }

// CargoAccount returns the hold of the shipment with an ID that the transport rules give out.
func CargoAccount(id uint32) Account { return Account{KindCargo, id} }

// ConstructionAccount returns the account for the cost of the building with an ID that the [Economy] gives
// out.
func ConstructionAccount(id uint32) Account { return Account{KindConstruction, id} }

// RecruitmentAccount returns the account for the cost of the unit with an ID that sim/military gives out.
func RecruitmentAccount(id uint32) Account { return Account{KindRecruitment, id} }

// Kind returns what the account stands for.
func (a Account) Kind() AccountKind { return a.kind }

// ID returns the ID of the nation, escrow, shipment, construction or recruitment. It is 0 only for [Outside].
func (a Account) ID() uint32 { return a.id }

func (a Account) valid() bool {
	return a == Outside || a.id != 0 && a.kind > KindOutside && a.kind < accountKindCount
}

func (a Account) compare(b Account) int {
	return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.id, b.id))
}

var (
	// ErrAmount reports an amount of zero or less.
	ErrAmount = errors.New("amount must be positive")
	// ErrAsset reports an asset that is not in the content.
	ErrAsset = errors.New("no such asset")
	// ErrAccount reports an account without an ID, or a move from an account to itself.
	ErrAccount = errors.New("invalid account")
	// ErrReason reports a reason that does not fit the accounts or the asset, such as a trade that
	// would create goods.
	ErrReason = errors.New("reason does not allow this move")
	// ErrInsufficient reports an account that holds less than the amount.
	ErrInsufficient = errors.New("insufficient balance")
	// ErrNotConserved reports goods or money that appeared or vanished without a move.
	ErrNotConserved = errors.New("ledger is not conserved")
)

// Transfer is one movement of goods or money.
type Transfer struct {
	From, To Account
	Asset    Asset
	// Amount is in thousandths and must be positive.
	Amount kernel.Quantity
	Reason Reason
}

// Ledger holds all goods and money of a match. Create it with [NewLedger]. It is not safe for
// concurrent use.
type Ledger struct {
	assets []Asset // Money, then the goods in key order. It never changes.
	// accounts holds the accounts that are not empty, in ascending order.
	accounts []row
	// flows holds, by reason and position in assets, how much moved from or to Outside.
	flows [reasonCount][]kernel.Quantity
	// open is the journal of the minute that is under way, and closed that of the minute before it.
	open, closed journal
	revision     uint64 // See Revision.
}

type row struct {
	account  Account
	balances []kernel.Quantity // By position in assets. At least one is above zero.
}

// NewLedger returns an empty ledger for the goods of the content.
func NewLedger(set *content.Set) *Ledger {
	l := &Ledger{assets: []Asset{Money}}
	for key := range set.Goods.All() {
		l.assets = append(l.assets, Asset(key))
	}
	l.flows = l.noFlows()
	return l
}

func (l *Ledger) noFlows() (flows [reasonCount][]kernel.Quantity) {
	for i := range flows {
		flows[i] = make([]kernel.Quantity, len(l.assets))
	}
	return flows
}

// Assets returns money and then every good in key order. The caller may change the slice.
func (l *Ledger) Assets() []Asset { return slices.Clone(l.assets) }

// assetIndex relies on the assets being sorted: '$' comes before every letter.
func (l *Ledger) assetIndex(asset Asset) (int, bool) { return slices.BinarySearch(l.assets, asset) }

func (l *Ledger) find(a Account) (int, bool) {
	return slices.BinarySearchFunc(l.accounts, a, func(r row, a Account) int { return r.account.compare(a) })
}

// Balance returns what an account holds of an asset. It is 0 for an account or asset that does not
// exist.
func (l *Ledger) Balance(a Account, asset Asset) kernel.Quantity {
	i, ok := l.find(a)
	column, known := l.assetIndex(asset)
	if !ok || !known {
		return 0
	}
	return l.accounts[i].balances[column]
}

// Balances iterates over what an account holds, leaving out zero, in the order of [Ledger.Assets].
// The loop body must not move anything from or to the account.
func (l *Ledger) Balances(a Account) iter.Seq2[Asset, kernel.Quantity] {
	return func(yield func(Asset, kernel.Quantity) bool) {
		i, ok := l.find(a)
		if !ok {
			return
		}
		for column, amount := range l.accounts[i].balances {
			if amount != 0 && !yield(l.assets[column], amount) {
				return
			}
		}
	}
}

// Accounts returns every account that is not empty: nations, then escrows, shipments,
// constructions and recruitments, each in ID order.
func (l *Ledger) Accounts() []Account {
	list := make([]Account, 0, len(l.accounts))
	for _, r := range l.accounts {
		list = append(list, r.account)
	}
	return list
}

// Flow returns how much of an asset has been created or destroyed for a reason since the match began.
// It is 0 for transfers.
func (l *Ledger) Flow(reason Reason, asset Asset) kernel.Quantity {
	column, ok := l.assetIndex(asset)
	if !ok || !reason.known() {
		return 0
	}
	return l.flows[reason][column]
}

// Move carries out the transfers in order, all of them or none. It is the only way to change a
// balance.
//
// If one is refused, nothing changes and the error wraps one of the errors of this package or
// [kernel.ErrOverflow]. Later transfers may use what earlier ones brought in, so put the inputs of a
// recipe before its outputs.
func (l *Ledger) Move(transfers ...Transfer) error {
	for i, t := range transfers {
		if err := l.move(t); err != nil {
			for _, done := range slices.Backward(transfers[:i]) {
				l.undo(done)
			}
			return fmt.Errorf("move %s for %s: %w", t.Asset, t.Reason, err)
		}
	}
	return nil
}

// move carries out one transfer, or changes nothing and returns an error.
func (l *Ledger) move(t Transfer) error {
	column, ok := l.assetIndex(t.Asset)
	switch {
	case t.Amount <= 0:
		return ErrAmount
	case !ok:
		return ErrAsset
	case !t.From.valid() || !t.To.valid() || t.From == t.To:
		return ErrAccount
	case !t.Reason.known() || !t.Reason.allows(t.Asset == Money) ||
		t.Reason.IsSource() != (t.From == Outside) || t.Reason.IsSink() != (t.To == Outside):
		return ErrReason
	case t.From != Outside && l.Balance(t.From, t.Asset) < t.Amount:
		return ErrInsufficient
	}
	if err := l.post(t, column, t.Amount); err != nil {
		return err
	}
	if t.From == Outside || t.To == Outside {
		// No balance can overflow if the total ever created does not, because it is never less than
		// the sum of all balances. No more can be destroyed than was created.
		if t.From == Outside {
			created, err := l.total(column, Reason.IsSource)
			if err == nil {
				_, err = created.Add(t.Amount)
			}
			if err != nil {
				_ = l.post(t, column, -t.Amount) // It was just added, so it can be taken out.
				return err
			}
		}
		l.flows[t.Reason][column] += t.Amount
	}
	l.add(t.From, column, -t.Amount)
	l.add(t.To, column, t.Amount)
	return nil
}

// undo reverses a transfer that move carried out. Everything after it must have been reversed.
func (l *Ledger) undo(t Transfer) {
	column, _ := l.assetIndex(t.Asset)
	_ = l.post(t, column, -t.Amount) // It was added, so it can be taken out.
	if t.From == Outside || t.To == Outside {
		l.flows[t.Reason][column] -= t.Amount
	}
	l.add(t.To, column, -t.Amount)
	l.add(t.From, column, t.Amount)
}

// add changes a balance whose new value is known to be valid, and keeps only accounts that hold
// something.
func (l *Ledger) add(a Account, column int, change kernel.Quantity) {
	if a == Outside {
		return
	}
	l.revision++
	i, ok := l.find(a)
	if !ok {
		l.accounts = slices.Insert(l.accounts, i, row{a, make([]kernel.Quantity, len(l.assets))})
	}
	balances := l.accounts[i].balances
	balances[column] += change
	if balances[column] == 0 && !slices.ContainsFunc(balances, func(q kernel.Quantity) bool { return q != 0 }) {
		l.accounts = slices.Delete(l.accounts, i, i+1)
	}
}

// total adds up the flows of an asset for the chosen reasons.
func (l *Ledger) total(column int, chosen func(Reason) bool) (sum kernel.Quantity, err error) {
	for reason := range Reason(reasonCount) {
		if !chosen(reason) {
			continue
		}
		if sum, err = sum.Add(l.flows[reason][column]); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// Check proves that goods and money are conserved: for each asset, what was created less what was
// destroyed is the sum of all balances, and nothing is below zero. An error wraps ErrNotConserved or
// [kernel.ErrOverflow] and means that the state can no longer be trusted. Run it after every economy
// tick.
func (l *Ledger) Check() error {
	for column, asset := range l.assets {
		created, err := l.total(column, Reason.IsSource)
		if err != nil {
			return fmt.Errorf("total %s created: %w", asset, err)
		}
		destroyed, err := l.total(column, Reason.IsSink)
		if err != nil {
			return fmt.Errorf("total %s destroyed: %w", asset, err)
		}
		var held kernel.Quantity
		for _, r := range l.accounts {
			if r.balances[column] < 0 {
				return fmt.Errorf("%w: a balance of %s is below zero", ErrNotConserved, asset)
			}
			if held, err = held.Add(r.balances[column]); err != nil {
				return fmt.Errorf("total %s held: %w", asset, err)
			}
		}
		for reason := range Reason(reasonCount) {
			amount := l.flows[reason][column]
			if amount < 0 || amount > 0 && !reason.IsSource() && !reason.IsSink() {
				return fmt.Errorf("%w: impossible flow of %s for %s", ErrNotConserved, asset, reason)
			}
		}
		if created-destroyed != held {
			return fmt.Errorf("%w: %s", ErrNotConserved, asset)
		}
	}
	return nil
}
