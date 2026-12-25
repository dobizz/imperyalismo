package diplomacy

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// ErrEncoding reports saved data that is not for the same nations and rules.
var ErrEncoding = errors.New("invalid relations data")

const (
	wordSize = 8
	// maxPoints is far above what a match can reach, and keeps sums of saved points from overflowing.
	maxPoints = 1 << 50
)

// AppendBinary appends the whole state to b, for state hashes and snapshots. Two values with the same
// state give the same bytes. The error is always nil.
//
// Every number is 8 bytes, big endian:
//
//	nations             how many, then the ID of each in ascending order
//	per nation          the causes of its reputation
//	per pair of nations the causes of the relation, for the pairs (1, 2), (1, 3), (2, 3), (1, 4) and so on
//
// Causes are written as how many there are, and then the position in [AllCauses] and the points of each.
// The rules come from the content, so its hash belongs next to this data.
func (r *Relations) AppendBinary(b []byte) ([]byte, error) {
	number := func(n int64) { b = binary.BigEndian.AppendUint64(b, uint64(n)) } //nolint:gosec // Two's complement.
	number(int64(len(r.nations)))
	for _, id := range r.nations {
		number(int64(id))
	}
	for _, t := range slices.Concat(r.trust, r.pairs) {
		number(int64(len(t)))
		for _, e := range t {
			number(int64(e.cause))
			number(e.points)
		}
	}
	return b, nil
}

// MarshalBinary returns the data of [Relations.AppendBinary].
func (r *Relations) MarshalBinary() ([]byte, error) { return r.AppendBinary(nil) }

// UnmarshalBinary replaces the state of relations from [NewRelations] with saved data. It accepts only
// what AppendBinary writes for the same nations and rules. On an error nothing changes.
func (r *Relations) UnmarshalBinary(data []byte) error {
	d := decoder{data: data}
	same := d.number() == int64(len(r.nations))
	for _, id := range r.nations {
		same = same && d.number() == int64(id)
	}
	if !same {
		return fmt.Errorf("%w: other nations", ErrEncoding)
	}
	trust, pairs := make([]tally, len(r.trust)), make([]tally, len(r.pairs))
	for i := range trust {
		trust[i] = d.tally(&r.reputation)
	}
	for i := range pairs {
		pairs[i] = d.tally(&r.relation)
	}
	if d.invalid || len(d.data) > 0 {
		return fmt.Errorf("%w: wrong causes or length", ErrEncoding)
	}
	r.trust, r.pairs = trust, pairs
	r.revision++
	return nil
}

// decoder reads numbers until the data turns out to be invalid. From then on it returns 0.
type decoder struct {
	data    []byte
	invalid bool
}

func (d *decoder) number() int64 {
	if d.invalid || len(d.data) < wordSize {
		d.invalid = true
		return 0
	}
	n := binary.BigEndian.Uint64(d.data)
	d.data = d.data[wordSize:]
	return int64(n) //nolint:gosec // Two's complement.
}

func (d *decoder) tally(s *scale) tally {
	var t tally
	last := int64(-1)
	for count := d.number(); count != 0 && !d.invalid; count-- {
		cause, points := d.number(), d.number()
		if cause <= last || cause >= int64(len(causes)) || points == 0 || points < -maxPoints || points > maxPoints {
			d.invalid = true
			return nil
		}
		last = cause
		t = append(t, entry{int(cause), points})
	}
	if value := s.value(t); value < s.minimum || value > s.maximum {
		d.invalid = true
	}
	return t
}
