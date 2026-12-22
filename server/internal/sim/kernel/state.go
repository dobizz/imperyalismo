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
	for i := range l.systems {
		s := &l.systems[i]
		name := s.name()
		c.Text(&name)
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
}
