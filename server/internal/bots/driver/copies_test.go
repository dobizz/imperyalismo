package driver

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// full returns a view with something in every part.
func full(t *testing.T) *pb.ViewSnapshot {
	t.Helper()
	view := &pb.ViewSnapshot{}
	m := view.ProtoReflect()
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		switch f := fields.Get(i); {
		case f.IsList():
			list := m.Mutable(f).List()
			list.Append(list.NewElement())
			list.Append(list.NewElement())
		case f.Kind() == protoreflect.MessageKind:
			m.Set(f, m.NewField(f))
		case f.Kind() == protoreflect.StringKind:
			m.Set(f, protoreflect.ValueOfString("x"))
		case f.Kind() == protoreflect.Uint32Kind:
			m.Set(f, protoreflect.ValueOfUint32(7))
		default:
			t.Fatalf("no value for %s", f.FullName())
		}
	}
	return view
}

// A part that is added to the view later must be copied too.
func TestCopiesHaveEveryPart(t *testing.T) {
	view := full(t)
	view.Hexes = nil
	var c copies
	first := c.of(view)
	if !proto.Equal(first, view) {
		t.Errorf("the copy is %v, want %v", first, view)
	}
	if empty := c.of(&pb.ViewSnapshot{}); !proto.Equal(empty, &pb.ViewSnapshot{}) {
		t.Errorf("the copy of an empty view is %v", empty)
	}
}

func TestCopiesAreMadeOnlyOfWhatChanged(t *testing.T) {
	var c copies
	before := full(t)
	first := c.of(before)
	now := full(t)
	now.Economy, now.Towns = before.GetEconomy(), before.GetTowns()
	now.Relations = []*pb.Relation{before.GetRelations()[0], {Nation: "new"}, {Nation: "newer"}}
	second := c.of(now)
	if !proto.Equal(second.GetRelations()[2], now.GetRelations()[2]) || second.GetRelations()[1].GetNation() != "new" {
		t.Errorf("relations %v", second.GetRelations())
	}
	if second.GetEconomy() != first.GetEconomy() || &second.GetTowns()[0] != &first.GetTowns()[0] ||
		second.GetRelations()[0] != first.GetRelations()[0] {
		t.Error("what is the same was copied again")
	}
	if second.GetMarket() == first.GetMarket() || second.GetUnits()[0] == first.GetUnits()[0] {
		t.Error("what is new was not copied")
	}
	if second.GetEconomy() == now.GetEconomy() || second.GetTowns()[0] == now.GetTowns()[0] ||
		second.GetMarket() == now.GetMarket() || second.GetRelations()[1] == now.GetRelations()[1] {
		t.Error("the brain got a part of the match")
	}

	moved := full(t)
	moved.Relations = []*pb.Relation{{Nation: "newest"}, now.GetRelations()[2]} // One is new and the other in another place.
	third := c.of(moved)
	if third.GetRelations()[0].GetNation() != "newest" || third.GetRelations()[1] != second.GetRelations()[2] {
		t.Error("what only moved was copied again")
	}
}

// A brain that breaks the rules harms only itself.
func TestABrainCannotChangeTheMatch(t *testing.T) {
	view := full(t)
	p := NewPlayer(PlayerConfig{NewID: counter(), Brain: brain(func(_ context.Context, turn bots.Turn) []*pb.Command {
		turn.View.Relations[0].Reputation, turn.View.Units[0].Id, turn.View.Relations = 99, 99, nil
		return nil
	})})
	for range 2 {
		p.See(view, nil)
		_, _ = p.Think(t.Context()) // It may stumble over what it did.
	}
	want := full(t)
	want.Hexes = nil
	if !proto.Equal(view, want) {
		t.Errorf("the match shows %v now", view)
	}
}
