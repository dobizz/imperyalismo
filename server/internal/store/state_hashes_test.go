package store_test

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func hashAt(tick int64) store.StateHash {
	return store.StateHash{Tick: tick, LastSequence: tick * 2, RulesetVersion: "7", Hash: []byte{byte(tick)}} //nolint:gosec // A test has small ticks.
}

func TestStateHashes(t *testing.T) {
	t.Parallel()
	s, _, lease := started(t)
	save := func(want []int64, hashes ...store.StateHash) {
		t.Helper()
		if differ, err := s.SaveStateHashes(t.Context(), lease, hashes); err != nil || !slices.Equal(differ, want) {
			t.Errorf("differ at %v, %v, want %v", differ, err, want)
		}
	}
	want := func(after int64, want ...store.StateHash) {
		t.Helper()
		if got, err := s.StateHashesAfter(t.Context(), lease.Match, after); err != nil || len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("after %d: %+v, %v", after, got, err)
		}
	}
	save(nil)
	want(-1)
	save(nil, hashAt(0), hashAt(30))
	save(nil, hashAt(20), hashAt(30)) // A write that is repeated.
	want(-1, hashAt(0), hashAt(20), hashAt(30))
	want(20, hashAt(30))
	want(math.MaxInt64)

	// The first hash of a tick stays, whatever comes later.
	other := func(tick int64) store.StateHash {
		h := hashAt(tick)
		h.LastSequence, h.Hash = 99, []byte{200}
		return h
	}
	again := hashAt(20)
	again.LastSequence = 99 // How many commands were known is no difference.
	save([]int64{0, 30}, other(30), again, hashAt(40), other(0))
	want(-1, hashAt(0), hashAt(20), hashAt(30), hashAt(40))

	// Recovery comes at least to the newest hash, and an older one does not turn time back.
	save(nil, hashAt(35))
	if m, err := s.MatchToRun(t.Context(), lease.Match); err != nil || m.CurrentTick != 40 {
		t.Errorf("current tick %d, %v", m.CurrentTick, err)
	}
	lease.Token++
	_, err := s.SaveStateHashes(t.Context(), lease, []store.StateHash{hashAt(50)})
	wantErr(t, "a lease that somebody else has", err, store.ErrLeaseLost)
	want(40)
}
