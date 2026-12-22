package kernel

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"
)

func testSeed() []byte {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i)
	}
	return seed
}

func mustStream(t *testing.T, seed []byte, name string) *Stream {
	t.Helper()
	stream, err := NewStream(seed, name)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func draw(t *testing.T, stream *Stream, n int64) int64 {
	t.Helper()
	v, err := stream.Int64N(n)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The expected values were printed by the authors' own C code, compiled unchanged:
//
//	https://prng.di.unimi.it/xoshiro256starstar.c
//	  sha256 01d518abeb28cdfc86d2d019f0ae4678fff37f25bc306c7367ee5298a7f443a7
//	https://prng.di.unimi.it/splitmix64.c
//	  sha256 920282fcf60da413d5d823b4049b4962db16816de59d5cc63507d816f2938742
//
// The second state is the first four outputs of splitmix64 from 0, the seeding they recommend.
func TestStreamMatchesReference(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		state     [4]uint64
		first     [10]uint64
		millionth uint64
	}{
		{
			name:  "small state",
			state: [4]uint64{1, 2, 3, 4},
			first: [10]uint64{
				0x0000000000002d00, 0x0000000000000000, 0x000000005a007080, 0x10e0000000009d80,
				0x10e0b61ce1009d80, 0x0870021ce143ad00, 0xe071c3c2e143f089, 0x75a1690ef7a20380,
				0x9309685b465c23f9, 0x284f3cc2e13e3c88,
			},
			millionth: 0xa1e003a4c7ee3326,
		},
		{
			name: "splitmix64 state",
			state: [4]uint64{
				0xe220a8397b1dcdaf, 0x6e789e6aa1b965f4, 0x06c45d188009454f, 0xf88bb8a8724c81ec,
			},
			first: [10]uint64{
				0x99ec5f36cb75f2b4, 0xbf6e1f784956452a, 0x1a5f849d4933e6e0, 0x6aa594f1262d2d2c,
				0xbba5ad4a1f842e59, 0xffef8375d9ebcaca, 0x6c160deed2f54c98, 0x8920ad648fc30a3f,
				0xdb032c0ba7539731, 0xeb3a475a3e749a3d,
			},
			millionth: 0xec96d2d5eae0cff7,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream := Stream{s: tt.state}
			var last uint64
			for i := range 1_000_000 {
				last = stream.next()
				if i < len(tt.first) && last != tt.first[i] {
					t.Fatalf("output %d = %#x, want %#x", i, last, tt.first[i])
				}
			}
			if last != tt.millionth {
				t.Fatalf("millionth output = %#x, want %#x", last, tt.millionth)
			}
		})
	}
}

// These values fix the derivation, so that a change to it cannot go unnoticed. They were computed
// separately with Python's hmac module.
func TestNewStreamDerivation(t *testing.T) {
	want := map[string]string{
		"combat":  "4c04f8a52452b8366723f89a2cebe7db0baa49fd957f0f241b8890a5a3581ac6",
		"economy": "05490bb76607d0699fdc986bc468de4a2fdb20b565f8d5348c99399265200a43",
	}
	for name, state := range want {
		got, err := mustStream(t, testSeed(), name).MarshalBinary()
		if err != nil || hex.EncodeToString(got) != state {
			t.Errorf("state of %q = %x, %v; want %s", name, got, err, state)
		}
	}
}

func TestNewStreamSeparatesSeeds(t *testing.T) {
	seed := testSeed()
	longer := append(testSeed(), 0) // HMAC alone would treat this as the same key.
	changed := testSeed()
	changed[31]++

	base := *mustStream(t, seed, "combat")
	for _, other := range [][]byte{longer, changed} {
		if *mustStream(t, other, "combat") == base {
			t.Errorf("seed %x gives the same stream as %x", other, seed)
		}
	}
	if *mustStream(t, seed, "combat") != base {
		t.Error("the same seed and name gave two different streams")
	}
}

func TestNewStreamRejectsShortSeed(t *testing.T) {
	for _, seed := range [][]byte{nil, {}, make([]byte, MinSeedSize-1)} {
		if stream, err := NewStream(seed, "combat"); stream != nil || !errors.Is(err, ErrSeedTooShort) {
			t.Errorf("%d byte seed: got %v, %v; want ErrSeedTooShort", len(seed), stream, err)
		}
	}
	mustStream(t, make([]byte, MinSeedSize), "combat")
}

func TestStreamsAreIndependent(t *testing.T) {
	const draws = 100
	alone := mustStream(t, testSeed(), "combat")
	var want [draws]int64
	for i := range want {
		want[i] = draw(t, alone, 1000)
	}

	combat := mustStream(t, testSeed(), "combat")
	economy := mustStream(t, testSeed(), "economy")
	for i := range want {
		for range i % 4 {
			draw(t, economy, 1000)
		}
		draw(t, mustStream(t, testSeed(), fmt.Sprintf("added-%d", i)), 1000)
		if got := draw(t, combat, 1000); got != want[i] {
			t.Fatalf("draw %d = %d, want %d: another stream changed it", i, got, want[i])
		}
	}
}

func TestStreamSaveAndRestore(t *testing.T) {
	original := mustStream(t, testSeed(), "combat")
	for range 1234 {
		draw(t, original, 6)
	}
	saved, err := original.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var restored Stream
	if err := restored.UnmarshalBinary(saved); err != nil {
		t.Fatal(err)
	}
	for i := range 1000 {
		if got, want := draw(t, &restored, math.MaxInt64), draw(t, original, math.MaxInt64); got != want {
			t.Fatalf("draw %d after restoring = %d, want %d", i, got, want)
		}
	}
}

func TestUnmarshalBinaryRejectsBadState(t *testing.T) {
	stream := mustStream(t, testSeed(), "combat")
	before := *stream
	for _, data := range [][]byte{nil, bytes.Repeat([]byte{1}, 31), bytes.Repeat([]byte{1}, 33), make([]byte, 32)} {
		if err := stream.UnmarshalBinary(data); !errors.Is(err, ErrStreamState) {
			t.Errorf("UnmarshalBinary(%x) = %v, want ErrStreamState", data, err)
		}
		if *stream != before {
			t.Fatalf("UnmarshalBinary(%x) changed the stream", data)
		}
	}
}

func TestInt64NRejectsBadInput(t *testing.T) {
	stream := mustStream(t, testSeed(), "combat")
	before := *stream
	for _, n := range []int64{0, -1, math.MinInt64} {
		if v, err := stream.Int64N(n); v != 0 || !errors.Is(err, ErrBound) {
			t.Errorf("Int64N(%d) = %d, %v; want ErrBound", n, v, err)
		}
	}
	if *stream != before {
		t.Error("a rejected bound used up a draw")
	}
	var unseeded Stream
	if v, err := unseeded.Int64N(6); v != 0 || !errors.Is(err, ErrStreamState) {
		t.Errorf("unseeded Int64N = %d, %v; want ErrStreamState", v, err)
	}
}

// With a bound of 3 × 2^61, a biased method is wrong by a wide margin: plain modulo gives the last
// third of the range 1/4 of the draws, and scaling without rejection gives 1/4 to one remainder of 3.
func TestInt64NIsUnbiased(t *testing.T) {
	t.Parallel()
	const (
		draws = 300_000
		third = int64(1) << 61
	)
	stream := mustStream(t, testSeed(), "bias")
	var thirds, remainders, small [3]int
	for range draws {
		v := draw(t, stream, 3*third)
		thirds[v/third]++
		remainders[v%3]++
		small[draw(t, stream, 3)]++
	}
	for name, counts := range map[string][3]int{"thirds": thirds, "remainders": remainders, "small": small} {
		for bucket, count := range counts {
			// The standard deviation is about 258, so this allows almost eight of them.
			if count < draws/3-2000 || count > draws/3+2000 {
				t.Errorf("%s: bucket %d has %d draws, want about %d", name, bucket, count, draws/3)
			}
		}
	}
}

func TestStreamStateIsNotPrinted(t *testing.T) {
	stream := mustStream(t, testSeed(), "combat")
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%d", "%x"} {
		for _, value := range []any{stream, *stream} {
			if got := fmt.Sprintf(verb, value); !strings.Contains(got, "secret") || len(got) != len("Stream(secret)") {
				t.Errorf("%s printed %q", verb, got)
			}
		}
	}
}

// FuzzInt64N checks the bound, the accepted draw against math/big, and that saving midway is exact.
func FuzzInt64N(f *testing.F) {
	for _, n := range []int64{1, 2, 3, 6, 1000, 1 << 62, 3 << 61, math.MaxInt64} {
		f.Add(testSeed(), "combat", n)
	}
	f.Fuzz(func(t *testing.T, seed []byte, name string, n int64) {
		stream, err := NewStream(seed, name)
		if len(seed) < MinSeedSize {
			if !errors.Is(err, ErrSeedTooShort) {
				t.Fatalf("err = %v, want ErrSeedTooShort", err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if n <= 0 {
			if _, err := stream.Int64N(n); !errors.Is(err, ErrBound) {
				t.Fatalf("err = %v, want ErrBound", err)
			}
			return
		}
		saved, err := stream.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		var oracle Stream
		if err := oracle.UnmarshalBinary(saved); err != nil {
			t.Fatal(err)
		}

		bound := big.NewInt(n)
		range64 := new(big.Int).Lsh(big.NewInt(1), 64)
		reject := new(big.Int).Mod(range64, bound)
		for range 20 {
			want, fraction := new(big.Int), new(big.Int)
			for {
				product := new(big.Int).Mul(new(big.Int).SetUint64(oracle.next()), bound)
				want.DivMod(product, range64, fraction)
				if fraction.Cmp(reject) >= 0 {
					break
				}
			}
			if got := draw(t, stream, n); got != want.Int64() || got < 0 || got >= n {
				t.Fatalf("Int64N(%d) = %d, want %s", n, got, want)
			}
		}
		if *stream != oracle {
			t.Fatal("the streams used a different number of draws")
		}
	})
}
