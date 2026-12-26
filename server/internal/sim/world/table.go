package world

import (
	"cmp"
	"errors"
	"iter"
	"slices"
)

// ErrIDsUsedUp reports that every ID of a kind has been given out.
var ErrIDsUsedUp = errors.New("no IDs left")

// entity is a row of a table. Zero is never the ID of a row, so it can mean "none".
type entity[K ~uint16 | ~uint32] interface{ entityID() K }

// table holds the entities of one kind in ascending ID order.
type table[K ~uint16 | ~uint32, E entity[K]] struct {
	rows []E
	last K // The newest ID given out, even if its row is gone.
}

// newTable returns a table of rows that have the IDs 1, 2, 3 and so on.
func newTable[K ~uint16 | ~uint32, E entity[K]](rows []E) table[K, E] {
	t := table[K, E]{rows: rows}
	if len(rows) > 0 {
		t.last = rows[len(rows)-1].entityID()
	}
	return t
}

// find returns the position of the first row whose ID is not below id, and whether it has that ID.
func (t *table[K, E]) find(id K) (int, bool) {
	// This is where it is as long as no row before it was removed. Provinces, towns and nations never are.
	if i := int(id) - 1; i >= 0 && i < len(t.rows) && t.rows[i].entityID() == id {
		return i, true
	}
	return slices.BinarySearchFunc(t.rows, id, func(e E, id K) int { return cmp.Compare(e.entityID(), id) })
}

func (t *table[K, E]) get(id K) (E, bool) {
	if i, ok := t.find(id); ok {
		return t.rows[i], true
	}
	var none E
	return none, false
}

// add appends the row that build returns for a new ID.
func (t *table[K, E]) add(build func(K) E) (K, error) {
	id := t.last + 1
	if id == 0 {
		return 0, ErrIDsUsedUp
	}
	t.last = id
	t.rows = append(t.rows, build(id))
	return id, nil
}

func (t *table[K, E]) remove(id K) bool {
	i, ok := t.find(id)
	if ok {
		t.rows = slices.Delete(t.rows, i, i+1)
	}
	return ok
}

// all iterates over copies of the rows in ID order. The loop body may change the table: rows that it
// removes before they are reached are skipped, and rows that it adds are not visited.
func (t *table[K, E]) all() iter.Seq[E] {
	return func(yield func(E) bool) {
		end := t.last
		for i := 0; i < len(t.rows); {
			row := t.rows[i]
			id := row.entityID()
			if id > end || !yield(row) {
				return
			}
			if i >= len(t.rows) || t.rows[i].entityID() != id { // Rows were removed, so this one moved or is gone.
				var found bool
				if i, found = t.find(id); !found {
					continue
				}
			}
			i++
		}
	}
}
