package world

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// SnapshotVersion is the version of the snapshot format. Raise it whenever the lines of a State method
// change. Matches outlive a release, so that release must then still read the version before it: put what is
// new behind [kernel.Coder.Since]. The lines are also what a state hash covers, so raise ruleset.Version with it.
//
// Version 2 added what buildings did in the last economy tick, the flows of goods and money, the morale of
// units and the recruitment queues.
//
// Version 3 added the surveys of provinces, the nations that know their deposits, blockades, what nations
// carried, and the orders to move and the marches of units.
//
// Version 4 added the kinds of orders and the stances of units, the world market, what nations know and research,
// and the price and time of a recruit in training.
//
// Version 5 added the strength of units, the spies of nations and the buildings that they stopped, and the secret
// that the luck of combat comes from.
//
// Version 6 added the rout of units and how long ago they were hit, and the unrest of provinces and when their
// owners got them.
//
// Version 7 added the agreements in treaties, the figures that embassies show and how short of supply units are.
//
// Version 8 added how far subsidies and loans are, which units are aboard which ship, the occupation of provinces and
// the sieges of towns.
//
// Version 9 added the wars, the truces and what gives a nation a cause for war, the reserves and standing orders of
// nations, and which of the workers that wait a rule asked for.
//
// Version 10 added the open offers of standing orders, and which buildings in the queues they asked for.
//
// Version 11 added who broke a pact a short while ago, the notices of war and the calls to arms.
//
// Version 12 added the points of both sides of a war, the peace conferences, and the minor nations with the favour
// that they have for others.
//
// Version 13 added what nations took in taxes in the hour, and the nations that were annexed.
//
// Version 14 added which nations lost the game, how, and which of them are minor nations now, the land of those at that
// time, the debts that were written off, and how the match ended.
//
// Version 15 added the Congress: its proposals, vote, ballots and last result, what is in force, and what each nation won.
//
// Version 16 added the blockades of harbours, and the raids on cargo that nations were told of.
//
// Version 17 added the points of the wars that are over, and the bands of the scores of the last hours.
//
// Version 18 added the total scores of the days and the adopted resolutions, for the results of the match.
//
// Version 19 added the places of the nations at the end of the last seasons.
//
// Version 20 added the moves of capitals that are under way.
//
// Version 21 added how the questions of historical events were answered, and which nations an event has touched.
const SnapshotVersion = 21

// oldestSnapshot is the oldest version that can be read.
const oldestSnapshot = 1

// A snapshot is snapshotMagic, the version in two bytes, the SHA-256 checksum of the state, and the
// state compressed with DEFLATE. All numbers are big endian.
const (
	snapshotMagic  = "IMPY"
	snapshotHeader = len(snapshotMagic) + 2 + sha256.Size
	// maxState is the largest state in bytes, many times that of a full match. It stops a small
	// snapshot from unpacking into all of the memory.
	maxState = 64 << 20
)

var (
	// ErrSnapshot reports data that is not a snapshot, or is damaged.
	ErrSnapshot = errors.New("invalid snapshot")
	// ErrSnapshotVersion reports a snapshot in a format of another version.
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// EncodeSnapshot returns a snapshot of a match between two ticks: its state, the random streams, the
// memory of the systems and the commands that wait. It is secret, like the world.
//
// Equal states can give different snapshots after an upgrade of Go, which may compress better.
// Compare hashes from [kernel.HashState] instead.
func EncodeSnapshot[W kernel.Stateful](loop *kernel.Loop[W]) ([]byte, error) {
	pack, err := CaptureSnapshot(loop)
	if err != nil {
		return nil, err
	}
	return pack()
}

// CaptureSnapshot copies the state for a snapshot, which is quick, and leaves the slow compression to
// pack. The match can go on in the meantime, because pack may run in any goroutine.
func CaptureSnapshot[W kernel.Stateful](loop *kernel.Loop[W]) (pack func() ([]byte, error), err error) {
	state, err := kernel.EncodeState(loop)
	if err != nil {
		return nil, fmt.Errorf("encode snapshot: %w", err)
	}
	return func() ([]byte, error) { return packState(state, maxState) }, nil
}

// Blank returns a world that holds nothing yet, for [DecodeSnapshot] to fill. The content must be the
// one that the saved world was built from.
func Blank(set *content.Set) *World { return &World{content: set} }

// DecodeSnapshot returns a match that carries on from a snapshot, with its state in blank. The systems
// must be the same as before, with new memory. No seed is needed, because the snapshot holds the
// position of every random stream.
//
// It returns an error that wraps [ErrSnapshot], [ErrSnapshotVersion] or [kernel.ErrEncoding] if the
// snapshot is damaged or does not fit. Discard the state and the systems then.
func DecodeSnapshot[W kernel.Stateful](data []byte, blank W, systems ...kernel.System[W]) (*kernel.Loop[W], error) {
	version, state, err := unpackState(data, maxState)
	if err != nil {
		return nil, err
	}
	loop, err := kernel.DecodeOldState(version, state, blank, systems...)
	if err != nil {
		return nil, fmt.Errorf("decode snapshot: %w", err)
	}
	return loop, nil
}

func packState(state []byte, limit int) ([]byte, error) {
	if len(state) > limit { // It could be written, but never read again.
		return nil, fmt.Errorf("%w: a state of %d bytes, the limit is %d", ErrSnapshot, len(state), limit)
	}
	checksum := sha256.Sum256(state)
	header := binary.BigEndian.AppendUint16([]byte(snapshotMagic), SnapshotVersion)
	packed := bytes.NewBuffer(append(header, checksum[:]...))
	// Only a bad level or a failing writer gives an error, and a buffer never fails.
	w, _ := flate.NewWriter(packed, flate.DefaultCompression)
	_, _ = w.Write(state)
	_ = w.Close()
	return packed.Bytes(), nil
}

func unpackState(data []byte, limit int) (version int, state []byte, err error) {
	if len(data) < snapshotHeader || string(data[:len(snapshotMagic)]) != snapshotMagic {
		return 0, nil, fmt.Errorf("%w: no header", ErrSnapshot)
	}
	version = int(binary.BigEndian.Uint16(data[len(snapshotMagic):]))
	if version < oldestSnapshot || version > SnapshotVersion {
		return 0, nil, fmt.Errorf("%w: %d, want %d to %d", ErrSnapshotVersion, version, oldestSnapshot, SnapshotVersion)
	}
	packed := bytes.NewReader(data[snapshotHeader:])
	state, err = io.ReadAll(io.LimitReader(flate.NewReader(packed), int64(limit)+1))
	switch {
	case err != nil:
		return 0, nil, fmt.Errorf("%w: %w", ErrSnapshot, err)
	case len(state) > limit:
		return 0, nil, fmt.Errorf("%w: the state is larger than %d bytes", ErrSnapshot, limit)
	case packed.Len() > 0:
		return 0, nil, fmt.Errorf("%w: %d bytes are left over", ErrSnapshot, packed.Len())
	case sha256.Sum256(state) != [sha256.Size]byte(data[snapshotHeader-sha256.Size:snapshotHeader]):
		return 0, nil, fmt.Errorf("%w: the checksum does not match", ErrSnapshot)
	}
	return version, state, nil
}
