package economy

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// ErrEncoding reports saved data that is not a ledger for the same goods.
var ErrEncoding = errors.New("invalid ledger data")

// AppendBinary appends the state of the ledger to b, for state hashes and snapshots, all but its journal,
// which [Ledger.StateFlows] codes. Two ledgers with the same balances and totals give the same bytes. The
// error is always nil.
//
// Every number is 8 bytes, big endian:
//
//	assets                                  how many, including money
//	reasons                                 how many, including the zero value
//	reasons × assets amounts                created or destroyed, by reason and then by asset
//	accounts                                how many are not empty
//	per account: kind, ID, assets amounts   in the order of Accounts
//
// Assets are in the order of [Ledger.Assets]. The content decides them, so its hash belongs next to
// this data.
func (l *Ledger) AppendBinary(b []byte) ([]byte, error) {
	number := func(n uint64) { b = binary.BigEndian.AppendUint64(b, n) }
	amounts := func(list []kernel.Quantity) {
		for _, q := range list {
			number(uint64(q)) //nolint:gosec // Two's complement, and never negative.
		}
	}
	number(uint64(len(l.assets)))
	number(reasonCount)
	for _, flows := range l.flows {
		amounts(flows)
	}
	number(uint64(len(l.accounts)))
	for _, r := range l.accounts {
		number(uint64(r.account.kind))
		number(uint64(r.account.id))
		amounts(r.balances)
	}
	return b, nil
}

// MarshalBinary returns the data of [Ledger.AppendBinary].
func (l *Ledger) MarshalBinary() ([]byte, error) { return l.AppendBinary(nil) }

// UnmarshalBinary replaces the state of a ledger from [NewLedger] with saved data. It accepts only what
// AppendBinary writes for the same goods, now or before it knew the newest reasons, and checks that the data is conserved. On an error the ledger
// is unchanged.
func (l *Ledger) UnmarshalBinary(data []byte) error {
	const size = 8
	if len(data)%size != 0 {
		return fmt.Errorf("%w: %d bytes", ErrEncoding, len(data))
	}
	words := make([]uint64, 0, len(data)/size)
	for word := range slices.Chunk(data, size) {
		words = append(words, binary.BigEndian.Uint64(word))
	}
	assets := len(l.assets)
	reasons := reasonCount
	if len(words) > 1 && words[1] == uint64(oldReasons) {
		reasons = oldReasons
	}
	head := 3 + reasons*assets
	if len(words) < head || words[0] != uint64(assets) || words[1] != uint64(reasons) {
		return fmt.Errorf("%w: other goods or reasons", ErrEncoding)
	}
	count, rows := words[head-1], words[head:]
	if width := 2 + assets; len(rows)%width != 0 || count != uint64(len(rows)/width) {
		return fmt.Errorf("%w: wrong number of accounts", ErrEncoding)
	}
	amounts := func(list []uint64) []kernel.Quantity {
		out := make([]kernel.Quantity, len(list))
		for i, n := range list {
			out[i] = kernel.Quantity(n) //nolint:gosec // Two's complement. Check rejects negative ones.
		}
		return out
	}
	restored := Ledger{assets: l.assets, flows: l.noFlows()}
	for i := range reasons {
		restored.flows[i] = amounts(words[2+i*assets:][:assets])
	}
	for r := range slices.Chunk(rows, 2+assets) {
		account := Account{AccountKind(r[0]), uint32(r[1])} //nolint:gosec // Compared below.
		if uint64(account.kind) != r[0] || uint64(account.id) != r[1] || !account.valid() || account == Outside {
			return fmt.Errorf("%w: unknown account", ErrEncoding)
		}
		if n := len(restored.accounts); n > 0 && restored.accounts[n-1].account.compare(account) >= 0 {
			return fmt.Errorf("%w: accounts out of order", ErrEncoding)
		}
		if !slices.ContainsFunc(r[2:], func(n uint64) bool { return n != 0 }) {
			return fmt.Errorf("%w: empty account", ErrEncoding)
		}
		restored.accounts = append(restored.accounts, row{account, amounts(r[2:])})
	}
	if err := restored.Check(); err != nil {
		return fmt.Errorf("%w: %w", ErrEncoding, err)
	}
	*l = restored
	return nil
}
