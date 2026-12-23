package kernel

import (
	"errors"
	"math"
	"math/bits"
)

var (
	// ErrOverflow reports a result that does not fit in a Quantity.
	ErrOverflow = errors.New("quantity overflow")
	// ErrDivideByZero reports a division by a zero Quantity.
	ErrDivideByZero = errors.New("quantity divided by zero")
)

// Quantity is an exact amount in thousandths of a unit: Quantity(1500) is 1.5 units.
//
// Use the methods for arithmetic, because Go's own operators wrap silently on overflow.
//
// Rounding rule: a result that falls between two thousandths is always rounded down,
// towards negative infinity. So 0.0005 becomes 0.000 and -0.0005 becomes -0.001. Rounding
// therefore never gives a holder more than the exact amount, whether it is stock or debt.
type Quantity int64

// One is a single whole unit.
const One Quantity = 1000

// FromInt returns n whole units, or ErrOverflow.
func FromInt(n int64) (Quantity, error) {
	return mulDiv(n, int64(One), 1)
}

// Add returns q + r, or ErrOverflow.
func (q Quantity) Add(r Quantity) (Quantity, error) {
	sum := q + r
	if (sum < q) != (r < 0) {
		return 0, ErrOverflow
	}
	return sum, nil
}

// Sub returns q - r, or ErrOverflow.
func (q Quantity) Sub(r Quantity) (Quantity, error) {
	diff := q - r
	if (diff > q) != (r < 0) {
		return 0, ErrOverflow
	}
	return diff, nil
}

// Mul returns q × r rounded down, or ErrOverflow.
func (q Quantity) Mul(r Quantity) (Quantity, error) {
	return mulDiv(int64(q), int64(r), int64(One))
}

// Div returns q ÷ r rounded down. It returns ErrDivideByZero if r is zero, or ErrOverflow.
func (q Quantity) Div(r Quantity) (Quantity, error) {
	if r == 0 {
		return 0, ErrDivideByZero
	}
	return mulDiv(int64(q), int64(One), int64(r))
}

// Scale returns q × n ÷ d rounded down, with an exact product. n and d are plain numbers, not thousandths.
// It returns ErrDivideByZero if d is zero, or ErrOverflow.
func (q Quantity) Scale(n, d int64) (Quantity, error) {
	if d == 0 {
		return 0, ErrDivideByZero
	}
	return mulDiv(int64(q), n, d)
}

// mulDiv returns a × b ÷ c rounded down, keeping the full 128-bit product. c must not be zero.
func mulDiv(a, b, c int64) (Quantity, error) {
	negative := (a < 0) != (b < 0) != (c < 0)
	divisor := magnitude(c)
	hi, lo := bits.Mul64(magnitude(a), magnitude(b))
	if hi >= divisor {
		return 0, ErrOverflow // The quotient needs more than 64 bits.
	}
	quotient, remainder := bits.Div64(hi, lo, divisor)

	if !negative {
		if quotient > math.MaxInt64 {
			return 0, ErrOverflow
		}
		return Quantity(quotient), nil
	}

	// Negative results reach one further than positive ones, to -2^63. When there is a
	// remainder, rounding down adds one to the magnitude.
	const limit = uint64(1) << 63
	if quotient > limit || (quotient == limit && remainder != 0) {
		return 0, ErrOverflow
	}
	if remainder != 0 {
		quotient++
	}
	return Quantity(-quotient), nil //nolint:gosec // Two's complement: exact up to a magnitude of 2^63.
}

// magnitude returns |v|, which for math.MinInt64 only fits in a uint64.
func magnitude(v int64) uint64 {
	if v < 0 {
		return -uint64(v) //nolint:gosec // Two's complement: exact for every negative v.
	}
	return uint64(v)
}
