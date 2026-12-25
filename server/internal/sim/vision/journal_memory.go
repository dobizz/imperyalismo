package vision

import (
	"encoding/binary"
	"math"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// names finds nations and provinces by their keys. The maps are for lookup only.
type names struct {
	nations, provinces       map[string]uint64
	nationKeys, provinceKeys []string // By ID.
}

func newNames(w *world.World) *names {
	n := &names{nations: map[string]uint64{"": 0}, provinces: map[string]uint64{"": 0}, nationKeys: []string{""}, provinceKeys: []string{""}}
	for x := range w.Nations() { // IDs run from 1 without gaps.
		n.nations[x.Key] = uint64(x.ID)
		n.nationKeys = append(n.nationKeys, x.Key)
	}
	for x := range w.Provinces() {
		n.provinces[x.Key] = uint64(x.ID)
		n.provinceKeys = append(n.provinceKeys, x.Key)
	}
	return n
}

// append writes the number of entries, and for each its kind; the IDs of the nation, the enemy and the province; the
// thing as its length and bytes; the rule, the topic, the reason and the place; twice the number of spans, and one more if
// it goes on; and for each span how long after the end of the one before it began, how long it is, the count and the
// amount. All numbers are unsigned varints.
func (j journal) append(data []byte, n *names) []byte {
	number := func(x uint64) { data = binary.AppendUvarint(data, x) }
	number(uint64(len(j)))
	for i := range j {
		e := &j[i]
		number(uint64(e.Kind))
		number(n.nations[e.Nation])
		number(n.nations[e.Enemy])
		number(n.provinces[e.Province])
		number(uint64(len(e.Thing)))
		data = append(data, e.Thing...)
		number(uint64(e.Rule))
		number(uint64(e.Topic))
		number(uint64(e.Reason))
		number(uint64(e.Place)) //nolint:gosec // Never negative.
		spans := 2 * uint64(len(e.Spans))
		if e.Going {
			spans++
		}
		number(spans)
		before := kernel.Tick(0)
		for _, s := range e.Spans {
			number(uint64(s.From - before)) //nolint:gosec // Spans are in the order of time.
			number(uint64(s.To - s.From))   //nolint:gosec // The same.
			number(uint64(s.Count))         //nolint:gosec // Positive.
			number(uint64(s.Amount))        //nolint:gosec // Never negative.
			before = s.To
		}
	}
	return data
}

// key reads an ID, and returns its key.
func (r *reader) key(keys []string) string {
	return keys[r.number(uint64(len(keys)-1))] //nolint:gosec // There is always the one for no ID.
}

// journal reads what append wrote.
func (r *reader) journal(tick uint64, n *names) journal {
	var j journal
	for count := r.number(mostEntries); count > 0 && !r.failed; count-- {
		var e Entry
		e.Kind = EntryKind(r.number(entryKinds)) //nolint:gosec // Below the limit, as in all that follows.
		e.Nation = r.key(n.nationKeys)
		e.Enemy = r.key(n.nationKeys)
		e.Province = r.key(n.provinceKeys)
		length := r.number(uint64(len(r.data)))
		if r.failed || length > uint64(len(r.data)) {
			r.failed = true
			return nil
		}
		e.Thing, r.data = string(r.data[:length]), r.data[length:]
		e.Rule = uint32(r.number(math.MaxUint32)) //nolint:gosec // As above.
		e.Topic = uint8(r.number(math.MaxUint8))  //nolint:gosec // As above.
		e.Reason = uint8(r.number(math.MaxUint8)) //nolint:gosec // As above.
		e.Place = int32(r.number(hexCount))       //nolint:gosec // As above.
		spans := r.number(2*(mostSpans+1) + 1)    // One that goes on may have one more.
		e.Going = spans%2 == 1
		before := uint64(0)
		for range spans / 2 {
			from := before + r.number(tick-before)
			to := from + r.number(tick-from)
			e.Spans = append(e.Spans, Span{
				From: kernel.Tick(from), To: kernel.Tick(to), //nolint:gosec // At most the tick.
				Count: int64(r.number(math.MaxInt64)), Amount: int64(r.number(math.MaxInt64)), //nolint:gosec // As above.
			})
			before = to
		}
		if e.Kind == 0 || len(e.Spans) == 0 || e.Going && !e.Kind.Lasts() {
			r.failed = true
		}
		j = append(j, e)
	}
	return j
}
