package kernel

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

const (
	minQ = Quantity(math.MinInt64)
	maxQ = Quantity(math.MaxInt64)
)

func TestQuantityArithmetic(t *testing.T) {
	tests := []struct {
		name string
		op   func(q, r Quantity) (Quantity, error)
		q, r Quantity
		want Quantity
		err  error
	}{
		{"add", Quantity.Add, 1500, -500, 1000, nil},
		{"add to max", Quantity.Add, maxQ - 1, 1, maxQ, nil},
		{"add above max", Quantity.Add, maxQ, 1, 0, ErrOverflow},
		{"add to min", Quantity.Add, minQ + 1, -1, minQ, nil},
		{"add below min", Quantity.Add, minQ, -1, 0, ErrOverflow},
		{"add min and min", Quantity.Add, minQ, minQ, 0, ErrOverflow},
		{"add min and max", Quantity.Add, minQ, maxQ, -1, nil},

		{"sub", Quantity.Sub, 1500, 2000, -500, nil},
		{"sub above max", Quantity.Sub, maxQ, -1, 0, ErrOverflow},
		{"sub below min", Quantity.Sub, minQ, 1, 0, ErrOverflow},
		{"sub zero from min", Quantity.Sub, minQ, 0, minQ, nil},
		{"negate min", Quantity.Sub, 0, minQ, 0, ErrOverflow},
		{"sub min from -1", Quantity.Sub, -1, minQ, maxQ, nil},
		{"sub min from min", Quantity.Sub, minQ, minQ, 0, nil},

		{"mul", Quantity.Mul, 1500, 2500, 3750, nil},
		{"mul rounds positive down", Quantity.Mul, 1, 999, 0, nil},
		{"mul rounds negative down", Quantity.Mul, -1, 1, -1, nil},
		{"mul two negatives rounds down", Quantity.Mul, -1, -999, 0, nil},
		{"mul exact negative", Quantity.Mul, -1500, 2000, -3000, nil},
		{"mul needs 128 bits", Quantity.Mul, maxQ, One, maxQ, nil},
		{"mul min by one", Quantity.Mul, minQ, One, minQ, nil},
		{"mul min by minus one", Quantity.Mul, minQ, -One, 0, ErrOverflow},
		{"mul min by min", Quantity.Mul, minQ, minQ, 0, ErrOverflow},
		{"mul min by zero", Quantity.Mul, minQ, 0, 0, nil},
		{"mul just above max", Quantity.Mul, maxQ, One + 1, 0, ErrOverflow},
		{"mul just below min", Quantity.Mul, minQ, One + 1, 0, ErrOverflow},

		{"div", Quantity.Div, 1000, 4000, 250, nil},
		{"div rounds positive down", Quantity.Div, 2000, 3000, 666, nil},
		{"div rounds negative down", Quantity.Div, -2000, 3000, -667, nil},
		{"div by negative rounds down", Quantity.Div, 2000, -3000, -667, nil},
		{"div two negatives rounds down", Quantity.Div, -2000, -3000, 666, nil},
		{"div min by one", Quantity.Div, minQ, One, minQ, nil},
		{"div min by minus one", Quantity.Div, minQ, -One, 0, ErrOverflow},
		{"div min by min", Quantity.Div, minQ, minQ, One, nil},
		{"div small by min", Quantity.Div, 1, minQ, -1, nil},
		{"div quotient above 64 bits", Quantity.Div, maxQ, 1, 0, ErrOverflow},
		{"div by zero", Quantity.Div, 1, 0, 0, ErrDivideByZero},
		{"div zero by zero", Quantity.Div, 0, 0, 0, ErrDivideByZero},
		{"div min by zero", Quantity.Div, minQ, 0, 0, ErrDivideByZero},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.op(tt.q, tt.r)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Fatalf("(%d, %d) = %d, %v; want %d, %v", tt.q, tt.r, got, err, tt.want, tt.err)
			}
		})
	}
}

// Rounding down from exactly -2^63 is the one case where the rounding itself overflows.
func TestMulDivOverflowsByRounding(t *testing.T) {
	// 5534023222112865485 × -5 ÷ 3 is -(2^63 + 1/3).
	if got, err := mulDiv(5534023222112865485, -5, 3); !errors.Is(err, ErrOverflow) {
		t.Fatalf("mulDiv = %d, %v; want ErrOverflow", got, err)
	}
}

func TestFromInt(t *testing.T) {
	tests := []struct {
		n    int64
		want Quantity
		err  error
	}{
		{0, 0, nil},
		{7, 7 * One, nil},
		{-7, -7 * One, nil},
		{math.MaxInt64 / 1000, 9223372036854775000, nil},
		{math.MaxInt64/1000 + 1, 0, ErrOverflow},
		{math.MinInt64 / 1000, -9223372036854775000, nil},
		{math.MinInt64/1000 - 1, 0, ErrOverflow},
		{math.MinInt64, 0, ErrOverflow},
	}
	for _, tt := range tests {
		if got, err := FromInt(tt.n); got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("FromInt(%d) = %d, %v; want %d, %v", tt.n, got, err, tt.want, tt.err)
		}
	}
}

// FuzzQuantity compares every operation with exact arithmetic in math/big.
func FuzzQuantity(f *testing.F) {
	edges := []int64{
		math.MinInt64, math.MinInt64 + 1, -1001, -1000, -999, -1, 0, 1, 999, 1000, 1001,
		math.MaxInt64 - 1, math.MaxInt64,
	}
	for _, a := range edges {
		for _, b := range edges {
			f.Add(a, b)
		}
	}
	thousand := big.NewInt(1000)

	f.Fuzz(func(t *testing.T, a, b int64) {
		x, y := big.NewInt(a), big.NewInt(b)
		q, r := Quantity(a), Quantity(b)

		sum, err := q.Add(r)
		checkExact(t, "add", a, b, sum, err, new(big.Int).Add(x, y))
		diff, err := q.Sub(r)
		checkExact(t, "sub", a, b, diff, err, new(big.Int).Sub(x, y))
		product, err := q.Mul(r)
		checkExact(t, "mul", a, b, product, err, floorDiv(new(big.Int).Mul(x, y), thousand))
		units, err := FromInt(a)
		checkExact(t, "from int", a, b, units, err, new(big.Int).Mul(x, thousand))

		scaled, err := q.Scale(3, b)
		if b == 0 {
			if scaled != 0 || !errors.Is(err, ErrDivideByZero) {
				t.Fatalf("scale(%d, 3, 0) = %d, %v; want ErrDivideByZero", a, scaled, err)
			}
		} else {
			checkExact(t, "scale by 3 over", a, b, scaled, err, floorDiv(new(big.Int).Mul(x, big.NewInt(3)), y))
		}

		quotient, err := q.Div(r)
		if b == 0 {
			if quotient != 0 || !errors.Is(err, ErrDivideByZero) {
				t.Fatalf("div(%d, 0) = %d, %v; want ErrDivideByZero", a, quotient, err)
			}
			return
		}
		checkExact(t, "div", a, b, quotient, err, floorDiv(new(big.Int).Mul(x, thousand), y))
	})
}

func checkExact(t *testing.T, op string, a, b int64, got Quantity, err error, want *big.Int) {
	t.Helper()
	if !want.IsInt64() {
		if got != 0 || !errors.Is(err, ErrOverflow) {
			t.Fatalf("%s(%d, %d) = %d, %v; want ErrOverflow for %s", op, a, b, got, err, want)
		}
		return
	}
	if err != nil || int64(got) != want.Int64() {
		t.Fatalf("%s(%d, %d) = %d, %v; want %s", op, a, b, got, err, want)
	}
}

// floorDiv returns the greatest integer not above n ÷ d.
func floorDiv(n, d *big.Int) *big.Int {
	quotient, remainder := new(big.Int).QuoRem(n, d, new(big.Int))
	if remainder.Sign() != 0 && remainder.Sign() != d.Sign() {
		quotient.Sub(quotient, big.NewInt(1))
	}
	return quotient
}
