package calendar

import (
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// The numbers are those of the table in docs/design/architecture.md.
func TestYears(t *testing.T) {
	for _, tt := range []struct {
		days         int64
		total, year  kernel.Tick
		yearAfterAll int64
	}{
		{7, 3_024_000, 10_080, 1800},
		{14, 6_048_000, 20_160, 1800},
		{30, 12_960_000, 43_200, 1800},
		{0, 2 * 12_960_000, 43_200, 2100},
	} {
		c, err := New(tt.days)
		if err != nil {
			t.Fatal(err)
		}
		if c.YearLength() != tt.year {
			t.Errorf("%d days: a year has %d ticks, want %d", tt.days, c.YearLength(), tt.year)
		}
		for tick, want := range map[kernel.Tick]int64{
			0: 1500, tt.year - 1: 1500, tt.year: 1501, 117 * tt.year: 1617, tt.total - 1: tt.yearAfterAll - 1, tt.total: tt.yearAfterAll,
		} {
			if got := c.Year(tick); got != want {
				t.Errorf("%d days: tick %d is in %d, want %d", tt.days, tick, got, want)
			}
		}
	}
	if week, _ := New(7); week.End() != 3_024_000 || (Calendar{}).End() != 0 {
		t.Error("a match ends at the wrong tick")
	}
	if (Calendar{}).YearLength() != 43_200 {
		t.Error("the zero value is not an infinite match")
	}
}

func TestInvalidDays(t *testing.T) {
	for _, days := range []int64{-1, 3651, 1 << 62} {
		if _, err := New(days); !errors.Is(err, ErrDays) {
			t.Errorf("New(%d) = %v", days, err)
		}
		if _, err := reload(t, Calendar{days}); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("reading %d days: %v", days, err)
		}
	}
	if got, err := reload(t, Calendar{14}); err != nil || got.days != 14 {
		t.Errorf("reload = %+v, %v", got, err)
	}
}

func reload(t *testing.T, c Calendar) (Calendar, error) {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), &c)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	var read Calendar
	_, err = kernel.DecodeState(data, &read)
	return read, err
}
