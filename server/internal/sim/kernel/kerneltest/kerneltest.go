// Package kerneltest helps tests to check that state is deterministic and completely encoded.
package kerneltest

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unsafe"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// hashEvery is the number of ticks between comparisons. docs/design/architecture.md defines it.
const hashEvery = 300

// FirstDifference runs two matches side by side and compares their state hashes at the start, every
// 300 ticks and at the end. It returns the tick at which it found a difference, or -1 if there was
// none. Build must return a new loop with a new world each time.
//
// It finds rules that depend on the order of a map, on the clock or on anything else that is not
// part of the state.
func FirstDifference[W kernel.Stateful](ticks int, build func() (*kernel.Loop[W], error)) (kernel.Tick, error) {
	var loops [2]*kernel.Loop[W]
	for i := range loops {
		var err error
		if loops[i], err = build(); err != nil {
			return 0, err
		}
	}
	for n := 0; ; n++ {
		if n%hashEvery == 0 || n == ticks {
			var hashes [2]kernel.Hash
			for i, loop := range loops {
				var err error
				if hashes[i], err = kernel.HashState(loop); err != nil {
					return 0, err
				}
			}
			if hashes[0] != hashes[1] {
				return loops[0].Tick(), nil
			}
		}
		if n == ticks {
			return -1, nil
		}
		for _, loop := range loops {
			if err := loop.Step(); err != nil {
				return 0, err
			}
		}
	}
}

// Unencoded returns the path of every field below state that can change without changing the bytes
// that encode returns, or that has a type that cannot be state, such as a function or a float. A
// test that expects none fails as soon as somebody adds a field and forgets to encode it.
//
// State is a pointer. Unencoded changes each field, exported or not, and puts it back. It fills empty
// slices, maps and pointers with one zero value to look inside them, and tries only the first and
// last element of long ones. Fields named in skip, such as "World.content", are left out: list only
// what can be derived from other state. Encode runs about once for each field, so leave out of it what no field
// below state can change, if that takes long.
func Unencoded(state any, encode func() []byte, skip ...string) []string {
	w := &walker{encode: encode, skip: skip, now: encode()}
	v := reflect.ValueOf(state).Elem()
	w.walk(v.Type().Name(), v, func() {})
	if !bytes.Equal(w.now, encode()) { // Then the comparisons after the change prove nothing.
		w.missing = append(w.missing, v.Type().Name()+" (was not put back)")
	}
	return w.missing
}

type walker struct {
	encode  func() []byte
	now     []byte // What encode returns while no field is changed.
	skip    []string
	missing []string
}

// try reports the path unless the encoding changes when v is replaced. The commit function makes a
// change to v take effect where v is a copy, as in a map. It returns the encoding with the replacement.
func (w *walker) try(path string, v, replacement reflect.Value, commit func()) []byte {
	old := reflect.New(v.Type()).Elem()
	old.Set(v)
	v.Set(replacement)
	commit()
	changed := w.encode()
	if bytes.Equal(w.now, changed) {
		w.missing = append(w.missing, path)
	}
	v.Set(old)
	commit()
	return changed
}

func (w *walker) walk(path string, v reflect.Value, commit func()) {
	changed := reflect.New(v.Type()).Elem()
	switch v.Kind() {
	case reflect.Bool:
		changed.SetBool(!v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		changed.SetInt(v.Int() ^ 1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		changed.SetUint(v.Uint() ^ 1)
	case reflect.String:
		changed.SetString(v.String() + "x")
	case reflect.Struct:
		w.fields(path, v, commit)
		return
	case reflect.Array:
		w.elements(path, v, commit)
		return
	case reflect.Slice, reflect.Map, reflect.Pointer:
		w.container(path, v, commit)
		return
	default:
		w.missing = append(w.missing, fmt.Sprintf("%s (%s cannot be state)", path, v.Type()))
		return
	}
	w.try(path, v, changed, commit)
}

func (w *walker) fields(path string, v reflect.Value, commit func()) {
	name, _, _ := strings.Cut(v.Type().Name(), "[") // Without type arguments.
	for i := range v.NumField() {
		field := v.Type().Field(i)
		if slices.Contains(w.skip, name+"."+field.Name) {
			continue
		}
		// Going through the address gives access to unexported fields.
		address := unsafe.Pointer(v.Field(i).UnsafeAddr()) //nolint:gosec // The type is the field's own.
		w.walk(path+"."+field.Name, reflect.NewAt(field.Type, address).Elem(), commit)
	}
}

func (w *walker) elements(path string, v reflect.Value, commit func()) {
	for i := range v.Len() {
		if i == 0 || i == v.Len()-1 {
			w.walk(fmt.Sprintf("%s[%d]", path, i), v.Index(i), commit)
		}
	}
}

// container looks inside a value that can be empty, after filling it if it is.
func (w *walker) container(path string, v reflect.Value, commit func()) {
	if v.IsNil() || v.Kind() != reflect.Pointer && v.Len() == 0 {
		filled := reflect.New(v.Type()).Elem()
		switch v.Kind() {
		case reflect.Slice:
			filled.Set(reflect.MakeSlice(v.Type(), 1, 1))
		case reflect.Map:
			filled.Set(reflect.MakeMap(v.Type()))
			filled.SetMapIndex(reflect.Zero(v.Type().Key()), reflect.Zero(v.Type().Elem()))
		default:
			filled.Set(reflect.New(v.Type().Elem()))
		}
		empty := w.now
		w.now = w.try(path, v, filled, commit)

		old := reflect.New(v.Type()).Elem()
		old.Set(v)
		v.Set(filled)
		commit()
		defer func() {
			v.Set(old)
			commit()
			w.now = empty
		}()
	}
	switch v.Kind() {
	case reflect.Slice:
		w.elements(path, v, commit)
	case reflect.Map:
		key := v.MapKeys()[0]
		value := reflect.New(v.Type().Elem()).Elem()
		value.Set(v.MapIndex(key))
		w.walk(fmt.Sprintf("%s[%v]", path, key), value, func() {
			v.SetMapIndex(key, value)
			commit()
		})
	default:
		w.walk(path, v.Elem(), commit)
	}
}
