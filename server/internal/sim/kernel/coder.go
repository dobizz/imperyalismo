package kernel

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// ErrEncoding reports state data that is damaged or was written for something else.
var ErrEncoding = errors.New("invalid state data")

// Stateful is implemented by everything that belongs to the state of a match.
type Stateful interface {
	// State passes a pointer to each part of the state to the Coder, always in the same order. The
	// same method writes, hashes and reads, so each field has one line in one place.
	//
	// It must reach slices in their stored order and never iterate over a map. When Reading,
	// it must check whatever other code relies on, and call Fail if that does not hold.
	State(c *Coder)
}

// Coder passes over state in one fixed order and either writes each value or reads it back. The
// encoding is canonical: equal states give equal bytes, and reading accepts only what writing
// produces. The bytes contain secrets.
//
// The first error stops it: later calls do nothing, and leave their values alone.
type Coder struct {
	mode coderMode
	data []byte // Written so far, or left to read.
	err  error
	// version is the format of the state that is being read, see DecodeOldState. 0 is the newest.
	version int
}

type coderMode uint8

const (
	writing coderMode = iota
	hashing
	reading
)

// Reading reports whether values are being read. Only then can they be wrong.
func (c *Coder) Reading() bool { return c.mode == reading }

// Hashing reports whether the bytes are for a hash and not for a snapshot. Use it to leave out what
// has not taken effect yet, such as commands that wait for their tick.
func (c *Coder) Hashing() bool { return c.mode == hashing }

// Since reports whether the state has what version n of its format added. That is so unless it is read from
// an older one. Leave the values alone if it is not, and make sure that what a new state has fits.
func (c *Coder) Since(n int) bool { return c.version == 0 || c.version >= n }

// Err returns the first error.
func (c *Coder) Err() error { return c.err }

// Fail records a problem with the state. When reading, it means that the data is damaged.
func (c *Coder) Fail(format string, args ...any) {
	c.fail(fmt.Errorf("%w: %s", ErrEncoding, fmt.Sprintf(format, args...)))
}

func (c *Coder) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

// Bool codes a bool.
func (c *Coder) Bool(v *bool) {
	var b uint8
	if *v {
		b = 1
	}
	CodeInt(c, &b)
	if b > 1 {
		c.Fail("%d is not a bool", b)
	}
	if c.Reading() && c.err == nil {
		*v = b == 1
	}
}

// Text codes a string.
func (c *Coder) Text(v *string) { codeText(c, v) }

// Bytes codes a byte slice of any length. A nil one is read back as empty.
func (c *Coder) Bytes(v *[]byte) { codeText(c, v) }

func codeText[T ~string | ~[]byte](c *Coder, v *T) {
	size := len(*v)
	c.size(&size)
	switch {
	case c.err != nil:
	case c.Reading():
		*v = T(bytes.Clone(c.data[:size])) // Not a view of the data, which would keep all of it.
		c.data = c.data[size:]
	default:
		c.data = append(c.data, *v...)
	}
}

// Fixed codes as many bytes as v holds. Use it for arrays, such as hashes and command IDs.
func (c *Coder) Fixed(v []byte) {
	switch {
	case c.err != nil:
	case !c.Reading():
		c.data = append(c.data, v...)
	case len(c.data) < len(v):
		c.Fail("the data ends early")
	default:
		copy(v, c.data)
		c.data = c.data[len(v):]
	}
}

// size codes a number of items. Each item takes a byte or more, so a size that the remaining data
// cannot hold is refused before anything is allocated for it.
func (c *Coder) size(n *int) {
	size := uint64(*n) //nolint:gosec // A length is never negative.
	CodeInt(c, &size)
	if c.Reading() && c.err == nil {
		if size > uint64(len(c.data)) {
			c.Fail("%d items in %d bytes", size, len(c.data))
			return
		}
		*n = int(size) //nolint:gosec // At most the length of the data.
	}
}

// CodeList codes a slice, calling item for each element in order. An empty slice is read as nil.
func CodeList[T any](c *Coder, list *[]T, item func(*Coder, *T)) {
	size := len(*list)
	c.size(&size)
	if !c.Reading() {
		for i := range *list {
			item(c, &(*list)[i])
		}
		return
	}
	var items []T // It grows as items arrive, so a false size cannot claim much memory.
	for i := 0; i < size && c.err == nil; i++ {
		var zero T
		items = append(items, zero)
		item(c, &items[i])
	}
	if c.err == nil {
		*list = items
	}
}

type signed interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64
}

type unsigned interface {
	~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// CodeInt codes an integer of any type, in fewer bytes the closer it is to zero. A value that does
// not fit the type is refused when reading.
func CodeInt[T signed | unsigned](c *Coder, v *T) {
	if c.err != nil {
		return
	}
	var zero T
	isSigned := zero-1 < zero
	if !c.Reading() {
		if isSigned {
			c.data = binary.AppendVarint(c.data, int64(*v)) //nolint:gosec // T is signed.
		} else {
			c.data = binary.AppendUvarint(c.data, uint64(*v)) //nolint:gosec // T is unsigned.
		}
		return
	}

	raw, length := binary.Uvarint(c.data)
	if length <= 0 || length > 1 && c.data[length-1] == 0 { // The latter has a shorter form.
		c.Fail("not an integer")
		return
	}
	var value T
	var fits bool
	if isSigned {
		wide, _ := binary.Varint(c.data)
		value = T(wide) //nolint:gosec // Checked on the next line.
		fits = int64(value) == wide
	} else {
		value = T(raw)              //nolint:gosec // Checked on the next line.
		fits = uint64(value) == raw //nolint:gosec // T is unsigned.
	}
	if !fits {
		c.Fail("an integer is out of range")
		return
	}
	*v = value
	c.data = c.data[length:]
}
