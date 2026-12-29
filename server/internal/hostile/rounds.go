package hostile

import (
	"cmp"
	"fmt"
	"os"
	"strconv"
)

// Seeds returns the seeds with which an attack runs: as many as usual from 1 on, unless HOSTILE_SEED names the first one or
// HOSTILE_ROUNDS multiplies them. `make hostile` sets these. A failure names its seed, and HOSTILE_SEED alone runs it again
// among the next few.
func Seeds(usual int) ([]uint64, error) {
	first, err := strconv.ParseUint(cmp.Or(os.Getenv("HOSTILE_SEED"), "1"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("HOSTILE_SEED: %w", err)
	}
	rounds, err := strconv.ParseUint(cmp.Or(os.Getenv("HOSTILE_ROUNDS"), "1"), 10, 16)
	if err != nil {
		return nil, fmt.Errorf("HOSTILE_ROUNDS: %w", err)
	}
	seeds := make([]uint64, usual*int(rounds)) //nolint:gosec // At most 16 bits.
	for i := range seeds {
		seeds[i] = first + uint64(i) //nolint:gosec // Not negative.
	}
	return seeds, nil
}
