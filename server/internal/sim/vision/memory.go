package vision

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// seenUnit is a foreign unit as a nation last saw it. It deliberately has no ID of any kind. Nothing
// built from this may depend on which unit it was, and a player who could name it could ask the
// server about it.
type seenUnit struct {
	owner world.NationID
	kind  string
}

// standing finds the units on a hex. Units on one hex form a chain. Links are one more than a
// position in the list of units, so 0 is the end.
type standing struct {
	first []int32 // By the index of the hex.
	next  []int32 // By the position of the unit.
}

// remember records what the nations last saw on the hexes that are now dark, which is what was there
// in v.state.
//
// It leaves out foreign units that the nation still sees elsewhere, because it saw them go. A unit
// that went out of sight or was destroyed stays in memory, and so does one that comes into view
// again later: that it is the same unit is not for the nation to know.
func (v *Vision) remember() {
	if !slices.ContainsFunc(v.nations, func(s *sight) bool { return s != nil && len(s.dark) > 0 }) {
		return
	}
	units, stand := v.state.units, &v.stand
	if stand.first == nil {
		stand.first = make([]int32, hexCount)
	}
	stand.next = stand.next[:0]
	for position, u := range units {
		stand.next = append(stand.next, stand.first[u.index])
		stand.first[u.index] = int32(position) + 1 //nolint:gosec // Far fewer than 2^31 fit in memory.
	}
	for id, s := range v.nations {
		if s == nil {
			continue
		}
		for _, i := range s.dark {
			owner := v.state.owners[v.world.Tile(hexAt(i)).Province]
			occupier := v.state.occupiers[v.townAt[i]]
			s.log.add(i, hexState{markVisible, owner, occupier})
			s.lastSeen[i] = uint32(v.tick) + 1 //nolint:gosec // 32 bits last 27 years.
			s.lastOwner[i] = owner
			if occupier != 0 {
				s.lastOccupier[i] = occupier
			}
			var seen []seenUnit
			for link := stand.first[i]; link != 0; link = stand.next[link-1] {
				u := units[link-1]
				if int(u.Owner) != id && u.Carrier == 0 && (u.next < 0 || s.sources[u.next] == 0) {
					seen = append(seen, seenUnit{u.Owner, u.Type})
				}
			}
			if seen != nil {
				slices.SortFunc(seen, compareSeen)
				s.lastUnits[i] = seen
			}
		}
		s.dark = s.dark[:0]
	}
	for _, u := range units {
		stand.first[u.index] = 0
	}
}

func compareSeen(a, b seenUnit) int {
	return cmp.Or(cmp.Compare(a.owner, b.owner), cmp.Compare(a.kind, b.kind))
}

// darkWithUnits returns the keys of lastUnits in ascending order.
func (s *sight) darkWithUnits() []int32 { return slices.Sorted(maps.Keys(s.lastUnits)) }

// ErrMemory reports saved memory that is damaged or belongs to another world.
var ErrMemory = errors.New("vision memory does not fit the world")

// memoryVersion is the first byte of saved memory. Change it when the format changes, and keep reading the one
// before. Version 3 added the occupiers of towns that nations remember, and version 4 the journals.
const (
	memoryVersion = 4
	oldestMemory  = 2
)

// How saved memory describes a stretch of hexes. Any higher number is an explored stretch, and is
// markExplored more than the tick at which it was last visible.
const (
	markUnexplored = iota
	markVisible
	markExplored
)

// AppendMemory appends what the nations remember and the IDs of the units they see, which is the only
// part of vision that cannot be worked out from the world. It is secret. A state hash and a snapshot must both include it. Equal memory always
// gives equal bytes. Call it when the world has not changed since the last update, as is the case
// between two ticks.
//
// The format is a version byte and the secret of the IDs, followed by unsigned varints: the tick and
// the number of nations, and then for each nation, in ID order:
//
//   - its ID;
//   - stretches of equal hexes that together cover the map row by row, each as its length, a mark,
//     and for an explored stretch the owner then;
//   - the number of foreign units remembered, and for each, by hex, owner and type, the index of the
//     hex, the owner, and the type as its length and bytes;
//   - the last serial number given to a unit, the number of units that the nation sees, and for each,
//     in ID order, its ID and serial number;
//   - the number of occupied towns remembered, and for each, by hex, the index of the hex and the occupier;
//   - its journal, see [journal.append].
func (v *Vision) AppendMemory(data []byte) []byte {
	return v.appendMemory(data, true, func(world.NationID) bool { return true })
}

// AppendMemoryOf is like [Vision.AppendMemory], but as if no nation but one remembered anything. That takes a fraction of
// the time, and is enough for a copy of the match in which only this nation looks at the map. The copy has no journals.
func (v *Vision) AppendMemoryOf(data []byte, nation world.NationID) []byte {
	return v.appendMemory(data, false, func(id world.NationID) bool { return id == nation })
}

func (v *Vision) appendMemory(data []byte, journals bool, whole func(world.NationID) bool) []byte {
	number := func(n uint64) { data = binary.AppendUvarint(data, n) }
	data = append(data, memoryVersion)
	data = append(data, v.secret[:]...)
	number(uint64(v.tick)) //nolint:gosec // Never negative.
	number(v.nationCount())
	for id, s := range v.nations {
		if s == nil {
			continue
		}
		number(uint64(id))              //nolint:gosec // An index.
		if !whole(world.NationID(id)) { //nolint:gosec // An index.
			number(hexCount)
			number(markUnexplored)
			for range 5 { // No units, numbers, towns and entries.
				number(0)
			}
			continue
		}
		for i := int32(0); i < hexCount; {
			mark, owner := s.mark(i), s.lastOwner[i]
			start := i
			for i < hexCount && s.mark(i) == mark && s.lastOwner[i] == owner {
				i++
			}
			number(uint64(i - start)) //nolint:gosec // Positive.
			number(uint64(mark))
			if mark >= markExplored {
				number(uint64(owner))
			}
		}
		hexes := s.darkWithUnits()
		count := 0
		for _, i := range hexes {
			count += len(s.lastUnits[i])
		}
		number(uint64(count)) //nolint:gosec // Positive.
		for _, i := range hexes {
			for _, u := range s.lastUnits[i] {
				number(uint64(i)) //nolint:gosec // An index.
				number(uint64(u.owner))
				number(uint64(len(u.kind)))
				data = append(data, u.kind...)
			}
		}
		number(s.issued)
		count = 0
		for _, serial := range s.serials {
			if serial != 0 {
				count++
			}
		}
		number(uint64(count)) //nolint:gosec // Positive.
		for position, serial := range s.serials {
			if serial != 0 {
				number(uint64(v.state.units[position].ID))
				number(serial)
			}
		}
		number(uint64(len(s.lastOccupier)))
		for _, i := range slices.Sorted(maps.Keys(s.lastOccupier)) {
			number(uint64(i)) //nolint:gosec // An index.
			number(uint64(s.lastOccupier[i]))
		}
		if journals {
			data = s.journal.append(data, v.names)
		} else {
			number(0)
		}
	}
	return data
}

func (s *sight) mark(i int32) uint32 {
	switch s.level(i) {
	case Visible:
		return markVisible
	case Explored:
		return s.lastSeen[i] - 1 + markExplored
	}
	return markUnexplored
}

func (v *Vision) nationCount() uint64 {
	count := uint64(0)
	for _, s := range v.nations {
		if s != nil {
			count++
		}
	}
	return count
}

// Restore returns the vision that [Vision.AppendMemory] was called on. The world must be as it was
// then. The params may differ, because a new version can load an old match: hexes that are no longer
// in range count as last visible at the tick of the snapshot, and foreign units on them lose their IDs.
//
// It returns an error that wraps [ErrMemory] if the data does not fit.
func Restore(w *world.World, params Params, data []byte) (*Vision, error) {
	r := &reader{data: data}
	version := r.number(math.MaxUint8)
	if !r.failed && (version < oldestMemory || version > memoryVersion) {
		return nil, fmt.Errorf("%w: unknown version %d", ErrMemory, version)
	}
	v := newVision(w, params, r.secret())
	current := observe(w, params, state{})
	tick := r.number(math.MaxUint32 - markExplored)
	if count := r.number(math.MaxUint32); !r.failed && count != v.nationCount() {
		return nil, fmt.Errorf("%w: %d nations", ErrMemory, count)
	}
	visible := make([][]int32, len(v.nations))
	for id, s := range v.nations {
		if s == nil {
			continue
		}
		if r.number(math.MaxUint32) != uint64(id) { //nolint:gosec // An index.
			r.failed = true
		}
		visible[id] = r.hexes(s, tick, v.nations)
		r.units(s, v.nations)
		r.serials(s, current.units)
		if version >= 3 {
			r.occupations(s, v.nations, v.townAt)
		}
		if version >= 4 {
			s.journal = r.journal(tick, v.names)
		}
	}
	if r.failed || len(r.data) > 0 {
		return nil, fmt.Errorf("%w: damaged data", ErrMemory)
	}

	v.look(kernel.Tick(tick), current) //nolint:gosec // At most 32 bits.
	for i := range v.state.units {
		v.state.units[i].previous = int32(i) //nolint:gosec // Far fewer than 2^31 fit in memory.
	}
	v.number() // Only a nation that sees further than before needs new numbers.
	for id, s := range v.nations {
		for _, i := range visible[id] {
			if s.sources[i] == 0 {
				s.dark = append(s.dark, i)
				s.known++
			}
		}
	}
	v.remember()
	return v, nil
}

// reader reads saved memory. After a problem, failed is set and every read gives 0.
type reader struct {
	data   []byte
	failed bool
}

func (r *reader) secret() (s Secret) {
	if len(r.data) < len(s) {
		r.failed = true
		return s
	}
	copy(s[:], r.data)
	r.data = r.data[len(s):]
	return s
}

// number reads a number that is at most limit.
func (r *reader) number(limit uint64) uint64 {
	n, size := binary.Uvarint(r.data)
	if r.failed || size <= 0 || n > limit {
		r.failed = true
		return 0
	}
	r.data = r.data[size:]
	return n
}

// nation reads the ID of a nation, or 0. IDs run from 1 without gaps.
func (r *reader) nation(nations []*sight) world.NationID {
	return world.NationID(r.number(uint64(len(nations) - 1))) //nolint:gosec // Below the limit.
}

// hexes reads what a nation knows of each hex, and returns those that were visible.
func (r *reader) hexes(s *sight, tick uint64, nations []*sight) (visible []int32) {
	for i := int32(0); i < hexCount && !r.failed; {
		length := int32(r.number(uint64(hexCount - i))) //nolint:gosec // At most 54,000.
		mark := r.number(tick + markExplored)
		var owner world.NationID
		if mark >= markExplored {
			owner = r.nation(nations)
		}
		if length == 0 {
			r.failed = true
		}
		for end := i + length; i < end; i++ {
			switch mark {
			case markUnexplored:
			case markVisible:
				visible = append(visible, i)
			default:
				s.lastSeen[i] = uint32(mark - markExplored + 1) //nolint:gosec // Limited with the tick.
				s.lastOwner[i] = owner
				s.known++
			}
		}
	}
	return visible
}

// occupations reads the occupied towns that a nation remembers.
func (r *reader) occupations(s *sight, nations []*sight, townAt []world.ProvinceID) {
	count := r.number(hexCount)
	last := int32(-1)
	for ; count > 0 && !r.failed; count-- {
		i := int32(r.number(hexCount - 1)) //nolint:gosec // Below 54,000.
		occupier := r.nation(nations)
		// An occupation on a hex that is not explored would leak, and only a town can be occupied.
		if r.failed || i <= last || occupier == 0 || s.lastSeen[i] == 0 || townAt[i] == 0 {
			r.failed = true
			return
		}
		s.lastOccupier[i], last = occupier, i
	}
}

// units reads the foreign units that a nation remembers.
func (r *reader) units(s *sight, nations []*sight) {
	count := r.number(math.MaxUint32)
	for ; count > 0 && !r.failed; count-- {
		i := int32(r.number(hexCount - 1)) //nolint:gosec // Below 54,000.
		owner := r.nation(nations)
		length := r.number(uint64(len(r.data)))
		if r.failed || length > uint64(len(r.data)) || owner == 0 || s.lastSeen[i] == 0 {
			r.failed = true // A unit on a hex that is not explored would leak.
			return
		}
		s.lastUnits[i] = append(s.lastUnits[i], seenUnit{owner, string(r.data[:length])})
		r.data = r.data[length:]
	}
}

// serials reads the serial numbers of the units that a nation saw. The units are all those in the world.
func (r *reader) serials(s *sight, units []source) {
	s.serials = make([]uint64, len(units))
	s.issued = r.number(maxSerial)
	count := r.number(uint64(len(units)))
	taken := make(map[uint64]bool, count) // For lookup only.
	position := 0
	for ; count > 0 && !r.failed; count-- {
		id, serial := r.number(math.MaxUint32), r.number(s.issued)
		for position < len(units) && uint64(units[position].ID) < id {
			position++
		}
		if position == len(units) || uint64(units[position].ID) != id || serial == 0 || taken[serial] {
			r.failed = true // Two units with one ID would confuse the player and the server.
			return
		}
		s.serials[position] = serial
		taken[serial] = true
		position++
	}
}
