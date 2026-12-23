package state

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func queueCommand(province, building, good string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_QueueBuilding{
		QueueBuilding: &pb.QueueBuilding{Province: province, Building: building, Good: good},
	}}
}

func moveCommand(province string, entry, position uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_MoveConstruction{
		MoveConstruction: &pb.MoveConstruction{Province: province, Construction: entry, Position: position},
	}}
}

func cancelCommand(province string, entry uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelConstruction{
		CancelConstruction: &pb.CancelConstruction{Province: province, Construction: entry},
	}}
}

func trainCommand(province string, artisans, masters uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_TrainWorkers{
		TrainWorkers: &pb.TrainWorkers{Province: province, Artisans: artisans, Masters: masters},
	}}
}

// sendAll submits commands from a seat, runs them and returns the results.
func sendAll(t *testing.T, m *Match, seat kernel.Seat, commands ...*pb.Command) []kernel.Result {
	t.Helper()
	for i, c := range commands {
		payload, err := proto.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Submit(seat, kernel.CommandID{byte(m.Tick()), byte(i + 1)}, payload); err != nil { //nolint:gosec // Few.
			t.Fatal(err)
		}
	}
	for range kernel.MinDelay {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	var results []kernel.Result
	for _, o := range m.Outcomes() {
		results = append(results, o.Result)
	}
	return results
}

func TestEconomyCommands(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	expect := func(seat kernel.Seat, commands []*pb.Command, want ...kernel.Result) {
		t.Helper()
		got := sendAll(t, m, seat, commands...)
		if len(got) != len(want) {
			t.Fatalf("results = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("command %d: result %d, want %d", i, got[i], want[i])
			}
		}
	}
	expect(
		1, []*pb.Command{queueCommand("york", "port", ""), queueCommand("york", "grain_farm", ""), moveCommand("york", 2, 0)},
		kernel.Accepted, kernel.Accepted, kernel.Accepted,
	)
	york, _ := ownProvince(m.State(), 1, "york")
	if q := m.State().Economy.Queue(york); len(q) != 2 || q[0].Building != (economy.Building{Key: "grain_farm", Good: "grain"}) {
		t.Fatalf("queue = %+v", q)
	}
	// A foreign, a free and a missing province, and an entry that is not there, look the same.
	expect(2, []*pb.Command{
		queueCommand("york", "port", ""), queueCommand("acoma", "port", ""), queueCommand("atlantis", "port", ""),
		moveCommand("york", 1, 0), moveCommand("atlantis", 1, 0), cancelCommand("york", 1), cancelCommand("atlantis", 1),
	}, kernel.InvalidTarget, kernel.InvalidTarget, kernel.InvalidTarget, kernel.InvalidTarget, kernel.InvalidTarget,
		kernel.InvalidTarget, kernel.InvalidTarget)
	expect(
		1, []*pb.Command{cancelCommand("york", 1), cancelCommand("york", 1), queueCommand("york", "castle", "")},
		kernel.Accepted, kernel.InvalidTarget, kernel.Malformed,
	)
	expect(1, []*pb.Command{
		{},
		queueCommand("", "port", ""), queueCommand("york", "", ""), moveCommand("york", 0, 1), moveCommand("", 1, 1),
		cancelCommand("york", 0),
		{Intention: &pb.Command_QueueBuilding{}},
	}, kernel.Malformed, kernel.Malformed, kernel.Malformed, kernel.Malformed, kernel.Malformed, kernel.Malformed, kernel.Malformed)
	expect(
		1, []*pb.Command{trainCommand("york", 3, 1000), trainCommand("york", 1001, 0), trainCommand("york", 0, 1<<16), trainCommand("", 1, 1)},
		kernel.Accepted, kernel.Malformed, kernel.Malformed, kernel.Malformed,
	)
	expect(2, []*pb.Command{trainCommand("york", 0, 0), trainCommand("atlantis", 0, 0)}, kernel.InvalidTarget, kernel.InvalidTarget)
	if people := m.State().Economy.People(york); people.TrainArtisans != 3 || people.TrainMasters != 1000 {
		t.Errorf("people = %+v", people)
	}
	for m.Tick() < 300 {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	if q := m.State().Economy.Queue(york); len(q) != 1 || !q[0].Paid || q[0].Done != 1 {
		t.Errorf("queue = %+v, want work on the farm", q)
	}
	// The work in progress must survive a snapshot.
	restored, err := Restore(snapshot(t, m), config.Content)
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, restored) != hash(t, m) {
		t.Error("the restored match differs")
	}
}
