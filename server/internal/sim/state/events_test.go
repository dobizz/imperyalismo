package state

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// eventContent is the real content without the minor nations and with one invented event for Venice, which can have an invented cause.
func eventContent(t *testing.T, cause string, edits ...func(fstest.MapFS)) *content.Set {
	t.Helper()
	files := fstest.MapFS{}
	root := os.DirFS("../../../../content")
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(name, "events/") {
			return err
		}
		data, err := fs.ReadFile(root, name)
		files[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	delete(files, "nations/minor.yaml") // See withMinors.
	files["balance/test.yaml"] = &fstest.MapFile{Data: []byte("- {key: relation_test, value: 1}\n")}
	files["events/test.yaml"] = &fstest.MapFile{Data: []byte(`- key: test_event
  name: Test
  sources: ["Test fixture, not a real source"]
  text: Test
  window: {from: 1500, to: 1500}
  actors: [venice, ming_china]
  choices:
    - {key: gift, name: Gift, effects: [{kind: transfer_money, nation: venice, other: ming_china, money: 100}]}
    - {key: insult, name: Insult, effects: [{kind: relation, nation: venice, other: ming_china, cause: ` + cause + `}]}
  default: insult
  timeout_hours: 1
`)}
	for _, edit := range edits {
		edit(files)
	}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestEventCommands(t *testing.T) {
	t.Parallel()
	set := eventContent(t, "embargo")
	config := Config{Content: set, Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "venice", 2: "ming_china"}, Days: 7}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.State().Calendar.Year(10_080); got != 1501 {
		t.Errorf("a 7-day match is in %d after 10,080 ticks", got)
	}
	venice, _ := m.State().Nation(1)
	setMoney(t, m, venice, 1000)
	choose := func(event, choice string) *pb.Command {
		return &pb.Command{Intention: &pb.Command_ChooseEvent{ChooseEvent: &pb.ChooseEvent{Event: event, Choice: choice}}}
	}
	want := func(name string, seat kernel.Seat, command *pb.Command, result kernel.Result, money kernel.Quantity) {
		t.Helper()
		if got := send(t, m, seat, command); got != result || treasury(m, 1) != money {
			t.Errorf("%s: result %d with %d money, want %d and %d", name, got, treasury(m, 1), result, money)
		}
	}
	want("before it happened", 1, choose("test_event", "gift"), kernel.InvalidTarget, 1000)
	want("no event", 1, choose("", "gift"), kernel.Malformed, 1000)
	want("no choice", 1, choose("test_event", ""), kernel.Malformed, 1000)
	for m.Tick() < 300 {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	setMoney(t, m, venice, 1000) // without the taxes of these ticks
	// The question outlives a restart.
	if m, err = Restore(snapshot(t, m), set); err != nil {
		t.Fatal(err)
	}
	want("other nation", 2, choose("test_event", "gift"), kernel.InvalidTarget, 1000)
	want("missing event", 1, choose("no_event", "gift"), kernel.InvalidTarget, 1000)
	want("missing choice", 1, choose("test_event", "no_choice"), kernel.InvalidTarget, 1000)
	want("choice", 1, choose("test_event", "gift"), kernel.Accepted, 900)
	want("second choice", 1, choose("test_event", "insult"), kernel.InvalidTarget, 900)
	for tick := m.Tick() + 300; tick < 40_000; tick += 300 {
		if err := runEvents(m.State(), tick, nil); err != nil {
			t.Fatal(err)
		}
	}
	if treasury(m, 1) != 900 {
		t.Error("the event happened again")
	}
}

func TestNewRefusesUnknownCauses(t *testing.T) {
	t.Parallel()
	config := Config{Content: eventContent(t, "test"), Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "venice"}}
	if _, err := New(config); err == nil {
		t.Error("an event with an unknown cause was accepted")
	}
}
