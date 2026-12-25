package driver

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// think is a brain made of a function.
type think func(context.Context, bots.Turn) []*pb.Command

func (f think) Decide(ctx context.Context, turn bots.Turn) []*pb.Command { return f(ctx, turn) }

// brain returns a factory that gives every game the same brain.
func brain(f think) bots.New { return func(bots.Game) bots.Brain { return f } }

func counter() func() kernel.CommandID {
	n := byte(0)
	return func() kernel.CommandID { n++; return kernel.CommandID{n} }
}

func TestPlayerSeesWhatTheNationSees(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	var units []world.UnitID
	for i := range 400 {
		h, err := world.HexAt(random.IntN(world.Width), random.IntN(world.Height))
		if err != nil {
			t.Fatal(err)
		}
		id, err := w.AddUnit(world.NationID(i%4+1), worldtest.UnitType, h) //nolint:gosec // At most 4.
		if err != nil {
			t.Fatal(err)
		}
		units = append(units, id)
	}
	v := vision.New(w, vision.Params{Unit: func(world.Unit) int { return 4 }, Town: 4, Province: 1}, vision.Secret{1})
	feed, _ := v.Feed(1)

	var saw *pb.ViewSnapshot
	var game bots.Game
	p := NewPlayer(PlayerConfig{Level: "hard", Seed: 7, NewID: counter(), Brain: func(g bots.Game) bots.Brain {
		game = g
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command { saw = turn.View; return nil })
	}})
	owners := []world.NationID{0, 1, 2, 3, 4}
	for tick := 1; tick <= 120; tick++ {
		for i := tick % 2; i < len(units); i += 2 {
			u, _ := w.Unit(units[i])
			next := u.Hex.Neighbours()
			if err := w.MoveUnit(u.ID, next[random.IntN(len(next))]); err != nil {
				t.Fatal(err)
			}
		}
		if tick%3 == 0 { // Ownership changes too, seen or not.
			// Sea provinces are refused, which does not matter here.
			_ = w.SetOwner(world.ProvinceID(1+random.IntN(8)), owners[random.IntN(len(owners))]) //nolint:gosec // Small.
		}
		v.Update(kernel.Tick(tick))
		if random.IntN(4) != 0 {
			continue // A bot looks seldom.
		}
		p.See(feed.Catch())
		if _, err := p.Think(t.Context()); err != nil {
			t.Fatal(err)
		}
		want, _ := v.Snapshot(1)
		if !proto.Equal(saw, want) {
			t.Fatalf("tick %d: the view has %d runs of hexes, want %d", tick, len(saw.GetHexes()), len(want.GetHexes()))
		}
	}
	if game.Level != "hard" || game.Seed != 7 || game.Nation != saw.GetNation() || game.Nation == "" {
		t.Errorf("game = %+v", game)
	}
}

func TestMirrorKeepsOccupiers(t *testing.T) {
	m := mirror{}
	m.update(&pb.ViewSnapshot{Hexes: []*pb.HexRun{{
		Column: 2, Row: 1, Province: "p", Visible: true, Owner: "a", Terrain: []pb.Terrain{1, 2},
	}}}, nil)
	m.update(&pb.ViewSnapshot{}, &pb.ViewDelta{ChangedHexes: []*pb.HexChange{{
		Stretches: []uint32{content.MapWidth + 3, 1}, LastSeenTick: 9, Occupier: proto.String("b"),
	}}})
	runs := m.runs()
	if len(runs) != 2 || runs[1].GetOccupier() != "b" || runs[1].GetOwner() != "a" || runs[1].GetVisible() ||
		runs[1].GetLastSeenTick() != 9 || runs[1].GetColumn() != 3 {
		t.Errorf("runs = %v", runs)
	}
}

func TestPlayerOrders(t *testing.T) {
	p := NewPlayer(PlayerConfig{NewID: counter()})
	answer := []*pb.Command{nil, {Intention: &pb.Command_SetEmbargo{SetEmbargo: &pb.SetEmbargo{Nation: "\xff"}}}}
	for len(answer) < maxCommands+7 {
		answer = append(answer, &pb.Command{})
	}
	orders, refused := p.Orders(answer)
	if len(orders) != maxCommands-2 || refused != 7+2 {
		t.Fatalf("%d orders, %d refused", len(orders), refused)
	}
	decoded := &pb.Command{}
	if err := proto.Unmarshal(orders[0].Payload, decoded); err != nil ||
		decoded.GetClientCommandId() != gateway.FormatCommandID(orders[0].ID) {
		t.Errorf("payload = %v, %v", decoded, err)
	}
	// The one that could not be encoded has its result already.
	if len(p.results) != 1 || p.results[0].Command != answer[1] ||
		p.results[0].Result.GetCode() != pb.CommandResultCode(kernel.Malformed) {
		t.Errorf("results = %v", p.results)
	}
	if !p.Result(orders[0].ID, kernel.Accepted, 12) || p.Result(orders[0].ID, kernel.Accepted, 12) ||
		p.Result(kernel.CommandID{200}, kernel.Accepted, 1) {
		t.Error("Result() does not know which commands wait")
	}
	if got := p.results[1].Result; got.GetTick() != 12 || got.GetClientCommandId() != answer[2].GetClientCommandId() {
		t.Errorf("result = %v", got)
	}
}

func TestPlayerForgetsAfterAPanic(t *testing.T) {
	brains, calls := 0, 0
	var results []bots.Result
	p := NewPlayer(PlayerConfig{NewID: counter(), Brain: func(bots.Game) bots.Brain {
		brains++
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command {
			calls++
			results = turn.Results
			if calls == 2 {
				panic("the secret plan")
			}
			return []*pb.Command{{}}
		})
	}})
	p.See(&pb.ViewSnapshot{}, nil)
	answer, err := p.Think(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	orders, _ := p.Orders(answer)
	p.Result(orders[0].ID, kernel.Accepted, 1)
	if _, err = p.Think(t.Context()); !errors.Is(err, ErrPanic) || strings.Contains(err.Error(), "secret") ||
		!strings.Contains(err.Error(), "string") {
		t.Fatalf("Think() = %v", err)
	}
	if p.Result(orders[0].ID, kernel.Accepted, 1) || len(results) != 1 {
		t.Error("the commands are not forgotten")
	}
	if _, err = p.Think(t.Context()); err != nil || brains != 2 || len(results) != 0 {
		t.Errorf("%d brains, %d results, %v", brains, len(results), err)
	}
}
