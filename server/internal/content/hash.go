package content

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"reflect"
	"slices"
)

// hashVersion starts the hashed data. Change it when the encoding described in the package
// documentation changes.
const hashVersion = "imperyalismo-content-v1\n"

// hashSet returns the hash of a set whose tables are sorted.
func hashSet(s *Set) Hash {
	var fields []namedValue
	for _, k := range s.kinds() {
		if v := k.table.values(); v.Len() > 0 {
			fields = append(fields, namedValue{string(k.kind), v})
		}
	}
	return sha256.Sum256(appendRecord([]byte(hashVersion), fields))
}

type namedValue struct {
	name  string
	value reflect.Value
}

func appendRecord(b []byte, fields []namedValue) []byte {
	slices.SortFunc(fields, func(a, b namedValue) int { return cmp.Compare(a.name, b.name) })
	b = appendCount(append(b, 'm'), len(fields))
	for _, f := range fields {
		b = append(appendCount(b, len(f.name)), f.name...)
		b = appendValue(b, f.value)
	}
	return b
}

func appendValue(b []byte, v reflect.Value) []byte {
	switch v.Kind() {
	case reflect.Struct:
		var fields []namedValue
		for _, f := range schemaOf(v.Type()) {
			value := v.FieldByIndex(f.index)
			if f.optional && isZero(value) {
				continue
			}
			fields = append(fields, namedValue{f.name, value})
		}
		return appendRecord(b, fields)
	case reflect.Slice:
		b = appendCount(append(b, 'l'), v.Len())
		for i := range v.Len() {
			b = appendValue(b, v.Index(i))
		}
		return b
	case reflect.String:
		return append(appendCount(append(b, 's'), v.Len()), v.String()...)
	case reflect.Bool:
		if v.Bool() {
			return append(b, 'b', 1)
		}
		return append(b, 'b', 0)
	case reflect.Int64:
		return appendInt(append(b, 'i'), v.Int())
	default:
		panic(fmt.Sprintf("content: unsupported field type %s", v.Type()))
	}
}

// isZero treats an empty list like a missing one.
func isZero(v reflect.Value) bool {
	return v.IsZero() || v.Kind() == reflect.Slice && v.Len() == 0
}

func appendCount(b []byte, n int) []byte { return appendInt(b, int64(n)) }

func appendInt(b []byte, i int64) []byte {
	b, err := binary.Append(b, binary.BigEndian, i)
	if err != nil {
		panic(err) // impossible: an int64 has a fixed size
	}
	return b
}
