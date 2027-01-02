package content

import (
	"cmp"
	"encoding/hex"
	"iter"
	"reflect"
	"slices"
)

// Set is a complete, valid collection of content. It is shared between matches, so callers must
// not modify it or the slices inside its entries.
type Set struct {
	Map       Table[Province]
	Deposits  Table[DepositRegion]
	Rivers    Table[River]
	Nations   Table[Nation]
	Goods     Table[Good]
	Buildings Table[Building]
	Units     Table[Unit]
	Techs     Table[Tech]
	Events    Table[Event]
	Topics    Table[Topic]
	Balance   Table[Parameter]

	// Hash identifies the loaded values. See the package documentation.
	Hash Hash
}

// kinds lists the table for every kind, sorted by kind.
func (s *Set) kinds() []kindTable {
	return []kindTable{
		{KindBalance, &s.Balance},
		{KindBuildings, &s.Buildings},
		{KindEvents, &s.Events},
		{KindGoods, &s.Goods},
		{KindMap, &s.Map},
		{KindDeposits, &s.Deposits},
		{KindRivers, &s.Rivers},
		{KindNations, &s.Nations},
		{KindTechs, &s.Techs},
		{KindTopics, &s.Topics},
		{KindUnits, &s.Units},
	}
}

type kindTable struct {
	kind  Kind
	table table
}

// table is the part of [Table] that does not depend on the entry type.
type table interface {
	entryType() reflect.Type
	add(entry reflect.Value)
	sort()
	values() reflect.Value
}

// Hash is a SHA-256 content hash.
type Hash [32]byte

// String returns the hash in lowercase hexadecimal.
func (h Hash) String() string { return hex.EncodeToString(h[:]) }

type keyed interface{ contentKey() string }

// Table holds the entries of one kind in key order.
type Table[T keyed] struct{ entries []T }

// Len returns the number of entries.
func (t *Table[T]) Len() int { return len(t.entries) }

// Get returns the entry with the given key, and whether it exists.
func (t *Table[T]) Get(key string) (T, bool) {
	i, ok := slices.BinarySearchFunc(t.entries, key, func(e T, key string) int {
		return cmp.Compare(e.contentKey(), key)
	})
	if !ok {
		var zero T
		return zero, false
	}
	return t.entries[i], true
}

// All iterates over the entries in ascending key order (byte order), so it is safe to use in the
// simulation.
func (t *Table[T]) All() iter.Seq2[string, T] {
	return func(yield func(string, T) bool) {
		for _, e := range t.entries {
			if !yield(e.contentKey(), e) {
				return
			}
		}
	}
}

func (t *Table[T]) entryType() reflect.Type { return reflect.TypeFor[T]() }

func (t *Table[T]) add(entry reflect.Value) {
	t.entries = append(t.entries, entry.Interface().(T))
}

func (t *Table[T]) sort() {
	slices.SortFunc(t.entries, func(a, b T) int { return cmp.Compare(a.contentKey(), b.contentKey()) })
}

func (t *Table[T]) values() reflect.Value { return reflect.ValueOf(t.entries) }
