package mcptest

import (
	"fmt"
	"math/rand/v2"

	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// RandomView returns a view that has something in every field that can have something, most of it nonsense, with at most this
// many entries in each list. Matches of a test rarely have wars, spies, loans and a Congress all at once.
func RandomView(rng *rand.Rand, most int) *pb.ViewSnapshot {
	view := &pb.ViewSnapshot{}
	fill(rng, view.ProtoReflect(), most)
	view.Tick, view.Nation = 1+rng.Uint32N(1<<30), "venice"
	for _, units := range [][]*pb.Unit{view.GetUnits(), view.GetLastSeenUnits()} {
		for _, u := range units {
			u.Column, u.Row = rng.Uint32N(width), rng.Uint32N(height)
			if rng.IntN(2) == 0 {
				u.Owner = view.GetNation()
			}
		}
	}
	view.Hexes = nil
	for row := range uint32(height) {
		for column := rng.Uint32N(40); column < width; {
			run := &pb.HexRun{}
			fill(rng, run.ProtoReflect(), 1)
			run.Column, run.Row, run.Terrain = column, row, nil
			for range min(1+rng.Uint32N(60), width-column) {
				run.Terrain = append(run.Terrain, pb.Terrain(1+rng.Int32N(int32(len(pb.Terrain_name)-1)))) //nolint:gosec // Few.
			}
			view.Hexes = append(view.Hexes, run)
			column += uint32(len(run.GetTerrain())) + rng.Uint32N(30) //nolint:gosec // At most 60.
		}
	}
	for _, town := range view.GetTowns() {
		run := view.GetHexes()[rng.IntN(len(view.GetHexes()))]
		town.Column, town.Row = run.GetColumn(), run.GetRow()
	}
	return view
}

// RandomReport is the same for a report.
func RandomReport(rng *rand.Rand) *pb.AwayReport {
	report := &pb.AwayReport{}
	fill(rng, report.ProtoReflect(), 8)
	return report
}

// Random fills any message.
func Random(rng *rand.Rand, m protoreflect.Message) { fill(rng, m, 3) }

func fill(rng *rand.Rand, m protoreflect.Message, most int) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() && m.WhichOneof(o) != nil && rng.IntN(2) == 0 {
			continue
		}
		switch {
		case f.IsList():
			list := m.Mutable(f).List()
			for range rng.IntN(most + 1) {
				if f.Message() != nil {
					fill(rng, list.AppendMutable().Message(), min(most, 3))
				} else {
					list.Append(some(rng, f, 1))
				}
			}
		case f.Message() != nil:
			if rng.IntN(8) > 0 {
				fill(rng, m.Mutable(f).Message(), most)
			}
		default:
			m.Set(f, some(rng, f, 0))
		}
	}
}

// some returns a value for a field. An enum has at least this one.
func some(rng *rand.Rand, f protoreflect.FieldDescriptor, least int) protoreflect.Value {
	small := int64(rng.IntN(4)) * rng.Int64N(1<<20) // Often 0.
	switch f.Kind() {
	case protoreflect.StringKind:
		return protoreflect.ValueOfString([]string{"grain", "iron", "", fmt.Sprint("thing_", rng.IntN(50))}[rng.IntN(4)])
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(rng.IntN(2) == 0)
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(f.Enum().Values().Get(least + rng.IntN(f.Enum().Values().Len()-least)).Number())
	case protoreflect.Fixed64Kind, protoreflect.Uint64Kind:
		return protoreflect.ValueOfUint64(rng.Uint64())
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return protoreflect.ValueOfUint32(uint32(small)) //nolint:gosec // Small.
	case protoreflect.Int32Kind, protoreflect.Sint32Kind:
		return protoreflect.ValueOfInt32(int32(small) - 1000) //nolint:gosec // Small.
	case protoreflect.Int64Kind, protoreflect.Sint64Kind:
		return protoreflect.ValueOfInt64(small*1000 - 1000)
	}
	panic("no value for " + f.FullName())
}
