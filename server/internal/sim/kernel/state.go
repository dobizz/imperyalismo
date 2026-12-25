package kernel

import (
	"crypto/sha256"
	"encoding/hex"
)

// Hash identifies the state of a match. Two runs that agree on it are the same in every detail.
type Hash [sha256.Size]byte

// String returns the hash in hexadecimal.
func (h Hash) String() string { return hex.EncodeToString(h[:]) }

// HashState returns the hash of the whole state between two ticks: the tick, the random streams, the
// memory of the systems and the world. It leaves out commands that have not run yet, because when
// they arrived depends on the clock. A replay of the command log therefore gives the same hashes.
//
// It returns the error of Step if that failed, because the state is then half way through a tick.
func HashState[W Stateful](l *Loop[W]) (Hash, error) {
	data, err := encode(l, hashing)
	if err != nil {
		return Hash{}, err
	}
	return sha256.Sum256(data), nil
}

// EncodeState returns the whole state between two ticks, for a snapshot. Unlike a hash it includes the
// commands that wait. The bytes are secret. Errors are those of HashState.
func EncodeState[W Stateful](l *Loop[W]) ([]byte, error) { return encode(l, writing) }

// DecodeState returns a loop that carries on from state written by EncodeState. The world and the
// memory of the systems are overwritten, so pass new ones. The systems must be the same as before.
//
// It returns an error that wraps ErrEncoding if the data is damaged or does not fit. Discard the world
// and the systems then, because they may be half read.
func DecodeState[W Stateful](data []byte, world W, systems ...System[W]) (*Loop[W], error) {
	return DecodeOldState(0, data, world, systems...)
}

// DecodeOldState is DecodeState for state in a certain version of the format, which [Coder.Since] is about.
// 0 is the newest.
func DecodeOldState[W Stateful](version int, data []byte, world W, systems ...System[W]) (*Loop[W], error) {
	loop, err := newLoop(world, systems)
	if err != nil {
		return nil, err
	}
	c := &Coder{mode: reading, data: data, version: version}
	codeLoop(c, loop)
	if len(c.data) > 0 {
		c.Fail("%d bytes are left over", len(c.data))
	}
	if c.err != nil {
		return nil, c.err
	}
	return loop, nil
}

// Encode returns the state of one part of a match, without a loop. It is for a copy that lives shortly, see [Decode].
func Encode(part Stateful) ([]byte, error) {
	c := &Coder{mode: writing}
	part.State(c)
	return c.data, c.err
}

// Decode reads what [Encode] wrote into a new part. Errors are those of [DecodeState].
func Decode(data []byte, part Stateful) error {
	c := &Coder{mode: reading, data: data}
	part.State(c)
	if len(c.data) > 0 {
		c.Fail("%d bytes are left over", len(c.data))
	}
	return c.err
}

func encode[W Stateful](l *Loop[W], mode coderMode) ([]byte, error) {
	if l.failed != nil {
		return nil, l.failed
	}
	c := &Coder{mode: mode}
	codeLoop(c, l)
	return c.data, c.err
}

func codeLoop[W Stateful](c *Coder, l *Loop[W]) {
	CodeInt(c, &l.tick)
	if c.Reading() && l.tick < 0 {
		c.Fail("the tick is negative")
	}
	saved := 0
	for _, s := range l.systems {
		if !s.NoRandom {
			saved++
		}
	}
	count := saved
	CodeInt(c, &count)
	if count != saved {
		c.Fail("the state has %d systems, the match %d", count, saved)
	}
	for i := range l.systems {
		s := &l.systems[i]
		if s.NoRandom {
			continue
		}
		name := s.name()
		c.Text(&name)
		if name != s.name() {
			c.Fail("the state has system %q in place of %q", name, s.name())
		}
		s.random.state(c)
		if s.Memory != nil {
			s.Memory.State(c)
		}
	}
	l.world.State(c)
}

func (r *Stream) state(c *Coder) {
	for i := range r.s {
		CodeInt(c, &r.s[i])
	}
	if c.Reading() && r.s == [4]uint64{} {
		c.Fail("a random stream has no position") // The generator would stay at zero.
	}
}
