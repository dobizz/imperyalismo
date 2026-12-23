package kernel

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

// sample has a value of every kind that a Coder supports.
type sample struct {
	small  int8
	large  int64
	tiny   uint8
	huge   uint64
	flag   bool
	text   string
	bytes  []byte
	fixed  [3]byte
	list   []string
	nested [][]uint16
}

func (s *sample) State(c *Coder) {
	CodeInt(c, &s.small)
	CodeInt(c, &s.large)
	CodeInt(c, &s.tiny)
	CodeInt(c, &s.huge)
	c.Bool(&s.flag)
	c.Text(&s.text)
	c.Bytes(&s.bytes)
	c.Fixed(s.fixed[:])
	CodeList(c, &s.list, (*Coder).Text)
	CodeList(c, &s.nested, func(c *Coder, row *[]uint16) { CodeList(c, row, CodeInt[uint16]) })
}

func write(s Stateful) []byte {
	c := &Coder{}
	s.State(c)
	return c.data
}

func samples() []*sample {
	return []*sample{
		{},
		{
			math.MinInt8, math.MinInt64, math.MaxUint8, math.MaxUint64, true, "north\x00",
			[]byte{0xff, 0},
			[3]byte{1, 2, 3},
			[]string{"", "a"},
			[][]uint16{nil, {0, math.MaxUint16}},
		},
		{small: math.MaxInt8, large: math.MaxInt64, huge: 1 << 63},
	}
}

func TestCoderReadsWhatItWrote(t *testing.T) {
	t.Parallel()
	for i, s := range samples() {
		data := write(s)
		var got sample
		c := &Coder{mode: reading, data: data}
		got.State(c)
		if c.Err() != nil || len(c.data) != 0 || !bytes.Equal(write(&got), data) || got.text != s.text ||
			got.small != s.small || got.large != s.large || got.huge != s.huge || !bytes.Equal(got.bytes, s.bytes) || got.flag != s.flag {
			t.Errorf("sample %d: got %+v, want %+v, error %v, %d bytes left", i, got, *s, c.Err(), len(c.data))
		}
		// Every shorter piece ends too early, whatever the field.
		for end := range data {
			c := &Coder{mode: reading, data: data[:end]}
			new(sample).State(c)
			if !errors.Is(c.Err(), ErrEncoding) {
				t.Errorf("sample %d cut to %d bytes: error = %v", i, end, c.Err())
			}
		}
	}
}

func TestCoderRefusesOtherEncodings(t *testing.T) {
	t.Parallel()
	small, tiny, flag, text, list := int8(7), uint8(7), true, "kept", []uint8{7}
	tests := []struct {
		name string
		data []byte
		code func(*Coder)
	}{
		{"longer form of zero", []byte{0x80, 0}, func(c *Coder) { CodeInt(c, &tiny) }},
		{"more than 64 bits", bytes.Repeat([]byte{0xff}, 11), func(c *Coder) { CodeInt(c, &tiny) }},
		{"above uint8", []byte{0x80, 2}, func(c *Coder) { CodeInt(c, &tiny) }},
		{"above int8", []byte{0x80, 2}, func(c *Coder) { CodeInt(c, &small) }},
		{"bool of 2", []byte{2}, func(c *Coder) { c.Bool(&flag) }},
		{"text beyond the end", []byte{2, 'x'}, func(c *Coder) { c.Text(&text) }},
		{"huge list", []byte{0xff, 0xff, 0xff, 0xff, 0x0f, 1}, func(c *Coder) { CodeList(c, &list, CodeInt[uint8]) }},
		{"bad list item", []byte{2, 1, 0x80}, func(c *Coder) { CodeList(c, &list, CodeInt[uint8]) }},
	}
	for _, tt := range tests {
		c := &Coder{mode: reading, data: tt.data}
		tt.code(c)
		if !errors.Is(c.Err(), ErrEncoding) {
			t.Errorf("%s: error = %v", tt.name, c.Err())
		}
	}
	if small != 7 || tiny != 7 || !flag || text != "kept" || len(list) != 1 || list[0] != 7 {
		t.Error("a refused value was stored")
	}
}

func TestCoderKeepsTheFirstError(t *testing.T) {
	t.Parallel()
	for _, mode := range []coderMode{writing, reading} {
		c := &Coder{mode: mode, data: []byte{9, 9, 9}}
		c.Fail("first %d", 1)
		c.Fail("second")
		new(sample).State(c)
		if got := c.Err().Error(); got != "invalid state data: first 1" || len(c.data) != 3 {
			t.Errorf("error = %q with %d bytes, want the first error and no more work", got, len(c.data))
		}
	}
}

func FuzzCoder(f *testing.F) {
	for _, s := range samples() {
		f.Add(write(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var s sample
		c := &Coder{mode: reading, data: data}
		s.State(c)
		if c.Err() == nil && !bytes.Equal(write(&s), data[:len(data)-len(c.data)]) {
			t.Error("two encodings of one state")
		}
	})
}

// grown is a state whose second version has one more value.
type grown struct{ first, second int }

func (g *grown) State(c *Coder) {
	CodeInt(c, &g.first)
	if c.Since(2) {
		CodeInt(c, &g.second)
	}
	if !c.Since(1) {
		c.Fail("version 1 is the first")
	}
}

func TestOldState(t *testing.T) {
	t.Parallel()
	loop := mustLoop(t, &grown{first: 5, second: 6})
	data, err := EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		version int
		data    []byte
		want    grown
		bad     bool
	}{
		{0, data, grown{5, 6}, false},
		{2, data, grown{5, 6}, false},
		{3, data, grown{5, 6}, false},
		{1, data[:len(data)-1], grown{5, 0}, false},
		{1, data, grown{}, true},
		{2, data[:len(data)-1], grown{}, true},
	} {
		var got grown
		_, err := DecodeOldState(tt.version, tt.data, &got)
		if tt.bad != errors.Is(err, ErrEncoding) || !tt.bad && (err != nil || got != tt.want) {
			t.Errorf("version %d: %+v, %v", tt.version, got, err)
		}
	}
}
