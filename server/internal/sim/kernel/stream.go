package kernel

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
)

// MinSeedSize is the shortest match seed accepted, in bytes. A shorter seed could be found by
// trying them all, and the seed reveals every deposit on the map.
const MinSeedSize = 16

const (
	streamStateSize = 32
	// streamDomain separates this use of the seed from any other. Changing it changes every match.
	streamDomain = "imperyalismo/kernel/stream/v1"
)

var (
	// ErrSeedTooShort reports a match seed of fewer than MinSeedSize bytes.
	ErrSeedTooShort = errors.New("match seed too short")
	// ErrBound reports a random draw with a bound of zero or less.
	ErrBound = errors.New("random bound must be positive")
	// ErrStreamState reports a Stream that was never seeded, or saved state that is not valid.
	ErrStreamState = errors.New("invalid random stream state")
)

// Stream is one named sequence of random numbers. Each system draws from its own Stream, so a
// new system or an extra draw never changes what another system gets.
//
// The generator is xoshiro256** 1.0 by David Blackman and Sebastiano Vigna:
// https://prng.di.unimi.it/xoshiro256starstar.c. It is fast but not cryptographic: its state can
// be worked out from enough raw output. Treat the state and the draws as secret, like the seed.
//
// Create a Stream with NewStream or UnmarshalBinary; the zero value refuses to draw. Do not copy
// one, because both copies would then return the same numbers. It is not safe for concurrent use.
type Stream struct {
	s [4]uint64
}

// NewStream returns the start of the stream called name in the match with the given seed. The
// same seed and name always give the same stream, so call it once per name in a match.
//
// The state is HMAC-SHA256, keyed by the seed, over the domain, the seed length and the name. One
// stream's state therefore reveals neither the seed nor another stream.
func NewStream(seed []byte, name string) (*Stream, error) {
	if len(seed) < MinSeedSize {
		return nil, fmt.Errorf("stream %q: %w", name, ErrSeedTooShort)
	}
	mac := hmac.New(sha256.New, seed)
	mac.Write([]byte(streamDomain))
	// HMAC pads short keys with zeros. The length keeps a seed apart from its padded form.
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(len(seed))))
	mac.Write([]byte(name))

	stream := new(Stream)
	return stream, stream.UnmarshalBinary(mac.Sum(nil))
}

// Int64N returns a number from 0 to n-1, each equally likely.
//
// It returns ErrBound if n is zero or less, and ErrStreamState if the Stream was never seeded. It
// does not panic, so one bad rule cannot stop the server, and a failed call draws nothing.
func (r *Stream) Int64N(n int64) (int64, error) {
	if n <= 0 {
		return 0, fmt.Errorf("%w: %d", ErrBound, n)
	}
	if r.s == [4]uint64{} {
		return 0, ErrStreamState
	}
	// Lemire, "Fast Random Integer Generation in an Interval", https://arxiv.org/abs/1805.10941.
	// Rejecting the lowest 2^64 mod n fractions leaves the same number of draws for each result.
	bound := uint64(n)
	reject := -bound % bound
	for {
		result, fraction := bits.Mul64(r.next(), bound)
		if fraction >= reject {
			return int64(result), nil //nolint:gosec // result is below n.
		}
	}
}

// MarshalBinary returns the exact position in the stream, for a snapshot. It is secret.
func (r *Stream) MarshalBinary() ([]byte, error) {
	data := make([]byte, 0, streamStateSize)
	for _, word := range r.s {
		data = binary.BigEndian.AppendUint64(data, word)
	}
	return data, nil
}

// UnmarshalBinary restores a position saved by MarshalBinary. If data is not valid it returns
// ErrStreamState and leaves the Stream unchanged.
func (r *Stream) UnmarshalBinary(data []byte) error {
	if len(data) != streamStateSize {
		return fmt.Errorf("%w: %d bytes, want %d", ErrStreamState, len(data), streamStateSize)
	}
	var s [4]uint64
	for i := range s {
		s[i] = binary.BigEndian.Uint64(data[8*i:])
	}
	if s == [4]uint64{} {
		return fmt.Errorf("%w: all zero", ErrStreamState) // The generator would stay at zero.
	}
	r.s = s
	return nil
}

// Format hides the state from every fmt verb, so that it cannot reach a log by accident.
func (r Stream) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte("Stream(secret)"))
}

// next is xoshiro256** 1.0, step for step as in the authors' code.
func (r *Stream) next() uint64 {
	s := &r.s
	result := bits.RotateLeft64(s[1]*5, 7) * 9
	t := s[1] << 17

	s[2] ^= s[0]
	s[3] ^= s[1]
	s[1] ^= s[2]
	s[0] ^= s[3]
	s[2] ^= t
	s[3] = bits.RotateLeft64(s[3], 45)

	return result
}
