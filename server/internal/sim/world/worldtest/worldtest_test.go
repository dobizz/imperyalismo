package worldtest

import (
	"errors"
	"testing"
)

// Package world tests the fixture itself. This covers what callers see if it is ever broken.
func TestMustPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	must(0, errors.New("broken fixture"))
}

func TestFilesAreFresh(t *testing.T) {
	Files()[MapFile].Data[0] = 'x'
	if Files()[MapFile].Data[0] == 'x' {
		t.Error("changing the files changes later copies")
	}
	New()
}
