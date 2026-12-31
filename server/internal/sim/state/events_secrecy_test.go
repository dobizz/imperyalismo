package state

import (
	"bytes"
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
)

// These are the seats of the matches with an event in these tests.
const (
	venice  = kernel.Seat(1) // It is asked.
	ming    = kernel.Seat(2) // It is an actor too.
	england = kernel.Seat(3) // It is none.
)

// startWithEvent starts a match with an event of Venice and Ming China at the first economy tick that has the given
// conditions, effects and choices, or without any event if happens is false.
func startWithEvent(t *testing.T, happens bool, lines string) *Match {
	t.Helper()
	m, err := New(Config{
		Seed: []byte("sixteen byte seed"), Days: 7, Seats: map[kernel.Seat]string{venice: "venice", ming: "ming_china", england: "england"},
		Content: secretContent(t, happens, lines),
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func secretContent(t *testing.T, happens bool, lines string) *content.Set {
	t.Helper()
	return eventContent(t, "embargo", func(files fstest.MapFS) {
		window := "{from: 1500, to: 1500}"
		if !happens {
			window = "{from: 1800, to: 1800}"
		}
		files["events/test.yaml"] = &fstest.MapFile{Data: []byte(`- key: test_event
  name: Test
  sources: ["Test fixture, not a real source"]
  text: Test
  window: ` + window + `
  actors: [venice, ming_china]
` + lines)}
	})
}

const (
	// quietEvent does nothing to Ming China unless Venice pays.
	quietEvent = `  effects: [{kind: lose_good, nation: venice, good: grain, percent: 1}]
  choices:
    - {key: pay, name: Pay, effects: [{kind: transfer_money, nation: venice, other: ming_china, money: 1}]}
    - {key: wait, name: Wait}
  default: wait
  timeout_hours: 1
`
	// payingEvent gives Ming China something at once.
	payingEvent = `  effects: [{kind: transfer_money, nation: venice, other: ming_china, money: 1}]
  choices: [{key: pay, name: Pay}, {key: wait, name: Wait}]
  default: wait
  timeout_hours: 1
`
	// ofVenice is a condition about what only Venice knows, and is always met.
	ofVenice = "  conditions: [{kind: treasury_at_least, nation: venice, money: 1}]\n"
)

// received is all that a player and its agent get in a match up to tick 700. At tick 400 Venice answers that it waits.
func received(t *testing.T, m *Match, seat kernel.Seat) (messages [][]byte) {
	t.Helper()
	feed, ok := m.Feed(seat)
	if !ok {
		t.Fatal("no feed")
	}
	add := func(message proto.Message) {
		data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		messages = append(messages, data)
	}
	for m.Tick() < 700 {
		if m.Tick() == 400 {
			payload, err := proto.Marshal(chooseEvent("test_event", "wait"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Submit(venice, kernel.CommandID{1}, payload); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
		add(feed.Next())
	}
	view, _ := m.View(seat)
	add(view)
	journal, _ := m.Journal(seat)
	agent, show := agents().player(t.Name())
	show(sight{view, journal, func(payload []byte) (kernel.Result, error) { return m.tryNow(seat, payload) }})
	for _, answer := range read(t, agent, view, append(questions(view, false), tried(view)...)) {
		messages = append(messages, answer.data)
	}
	return messages
}

// Nobody can tell a match with an event from one without it, unless the event has changed something that the nation sees.
// England is no actor, so it does not even learn of the money. Ming China is one, but nothing happens to it.
func TestEventsAreSecretToOthers(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		lines string
		seat  kernel.Seat
		same  bool
	}{
		{"no actor", payingEvent, england, true},
		{"an actor to whom nothing happens", quietEvent, ming, true},
		{"an actor that gets something", payingEvent, ming, false},
		{"the nation that is asked", quietEvent, venice, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			with, without := startWithEvent(t, true, tt.lines), startWithEvent(t, false, tt.lines)
			same := slices.EqualFunc(received(t, with, tt.seat), received(t, without, tt.seat), bytes.Equal)
			if same != tt.same {
				t.Errorf("both matches look the same: %t", same)
			}
			asked := nationAt(t, with, venice)
			happened := eventBook{with.State()}.Happened(asked)
			if len(happened) != 1 || happened[0].Answer != "wait" || len(eventBook{without.State()}.Happened(asked)) != 0 {
				t.Error("the event did not happen, or in both matches, so this tests nothing")
			}
			a, _ := with.Journal(tt.seat)
			b, _ := without.Journal(tt.seat)
			told := func(e vision.Entry) bool { return e.Kind >= vision.HistoryQuestion && e.Kind <= vision.HistoryDecided }
			if slices.ContainsFunc(b, told) || slices.ContainsFunc(a, told) == tt.same {
				t.Errorf("the journals are %+v and %+v", a, b)
			}
		})
	}
}

// An actor sees the money come, but is not told why if that would tell it what another nation has.
func TestAnEventHidesItsConditions(t *testing.T) {
	t.Parallel()
	for conditions, hears := range map[string]bool{"": true, ofVenice: false} {
		m := startWithEvent(t, true, conditions+payingEvent)
		steps(t, m, 301)
		view, _ := m.View(ming)
		want := &pb.HistoricalEvents{Happened: []*pb.HistoricalEvent{{Event: "test_event", Tick: 300}}}
		if !hears {
			want = nil
		}
		if got := view.GetHistoricalEvents(); !proto.Equal(got, want) {
			t.Errorf("with the conditions %q it sees %v, want %v", conditions, got, want)
		}
		journal, _ := m.Journal(ming)
		if told := slices.ContainsFunc(journal, func(e vision.Entry) bool { return e.Kind == vision.HistoryHappened }); told != hears {
			t.Errorf("with the conditions %q its journal tells of the event: %t", conditions, told)
		}
	}
}

// Venice sees its question and later its answer, also after a restart. That it was asked, and what it said, is for it alone.
func TestAnswerInTheViews(t *testing.T) {
	t.Parallel()
	m := startWithEvent(t, true, quietEvent)
	steps(t, m, 310)
	check := func(name string, seat kernel.Seat, want *pb.HistoricalEvents) {
		t.Helper()
		restored, err := Restore(snapshot(t, m), secretContent(t, true, quietEvent))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []*Match{m, restored} {
			view, _ := m.View(seat)
			if got := view.GetHistoricalEvents(); !proto.Equal(got, want) {
				t.Errorf("%s: seat %d sees %v, want %v", name, seat, got, want)
			}
		}
	}
	event := func(tick uint32, choice string) *pb.HistoricalEvents {
		return &pb.HistoricalEvents{Happened: []*pb.HistoricalEvent{{Event: "test_event", Tick: tick, Choice: choice}}}
	}
	open := event(300, "")
	open.Questions = []*pb.EventQuestion{{
		Event: "test_event", Choices: []string{"pay", "wait"}, DefaultChoice: "wait", AskedTick: 300, DeadlineTick: 300 + 60*300,
	}}
	check("asked", venice, open)
	check("asked", ming, nil)
	if got := send(t, m, venice, chooseEvent("test_event", "pay")); got != kernel.Accepted {
		t.Fatalf("the answer gets %d", got)
	}
	answered := uint32(m.Tick()) //nolint:gosec // Small.
	check("answered", venice, event(300, "pay"))
	check("answered", ming, event(answered, ""))
	check("answered", england, nil)
}

func chooseEvent(event, choice string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ChooseEvent{ChooseEvent: &pb.ChooseEvent{Event: event, Choice: choice}}}
}

// An event that asks another nation, one that does not exist and one that is over give the same answer, byte for byte, and
// none of them changes anything.
func TestAnswersToEventsOfOthers(t *testing.T) {
	t.Parallel()
	m := startWithEvent(t, true, quietEvent)
	refused := func(name string, seat kernel.Seat, command *pb.Command) {
		t.Helper()
		if got := send(t, m, seat, command); got != kernel.InvalidTarget {
			t.Errorf("%s: %d, want %d", name, got, kernel.InvalidTarget)
		}
	}
	refused("before it happened", venice, chooseEvent("test_event", "pay"))
	steps(t, m, 310)
	for _, seat := range []kernel.Seat{ming, england} {
		refused("an open question of another nation", seat, chooseEvent("test_event", "pay"))
		refused("with a wrong choice", seat, chooseEvent("test_event", "no_choice"))
		refused("an event that does not exist", seat, chooseEvent("no_event", "pay"))
	}
	if len(eventBook{m.State()}.Questions(nationAt(t, m, venice))) != 1 {
		t.Fatal("another nation closed the question")
	}
	if got := send(t, m, venice, chooseEvent("test_event", "wait")); got != kernel.Accepted {
		t.Fatalf("the answer gets %d", got)
	}
	for _, seat := range []kernel.Seat{venice, ming, england} {
		refused("a question that is over", seat, chooseEvent("test_event", "pay"))
	}
	if got := (eventBook{m.State()}).Happened(nationAt(t, m, venice)); len(got) != 1 || got[0].Answer != "wait" {
		t.Errorf("the answer is now %+v", got)
	}
}
