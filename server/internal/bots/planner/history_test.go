package planner

import (
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// asks returns a view of a nation that an event waits for.
func asks(t testing.TB, nation, event string, stock ...*pb.Stock) *pb.ViewSnapshot {
	t.Helper()
	e, ok := set(t).Events.Get(event)
	if !ok {
		t.Fatalf("no event %s", event)
	}
	v := calm()
	v.Nation = nation
	for _, s := range stock {
		v.Economy.Stock = append(slices.DeleteFunc(v.Economy.Stock, func(old *pb.Stock) bool { return old.Good == s.Good }), s)
	}
	v.HistoricalEvents = &pb.HistoricalEvents{
		Questions: []*pb.EventQuestion{{Event: event, DefaultChoice: e.Default, DeadlineTick: 900}},
		Happened:  []*pb.HistoricalEvent{{Event: event}},
	}
	return v
}

func answers(t testing.TB, brain bots.Brain, v *pb.ViewSnapshot) (list []string) {
	t.Helper()
	for _, text := range talk(t, brain, v) {
		if choice, ok := strings.CutPrefix(text, "choose "); ok {
			list = append(list, choice)
		}
	}
	return list
}

// Easy and medium do what history did. Hard and insane take what is worth most, and the default if nothing is worth more.
func TestAnswersToHistoricalEvents(t *testing.T) {
	arms := stocks("arms", 400)[0]
	for name, tt := range map[string]struct {
		nation, event string
		stock         []*pb.Stock
		// weighed is what a level answers that weighs the choices.
		usual, weighed string
	}{
		"nothing to lose":     {"france", "french_revolution", nil, "call_the_troops", "call_the_troops"},
		"arms to lose":        {"france", "french_revolution", []*pb.Stock{arms}, "call_the_troops", "share_power"},
		"the default is best": {"france", "haitian_revolution", []*pb.Stock{arms}, "accept_freedom", "accept_freedom"},
		"soldiers for free":   {"ming_china", "ming_qing_transition", stocks("grain", 5000), "raise_troops", "raise_troops"},
		"a friend":            {"england", "chartered_companies", nil, "charter_a_company", "respect_the_claim"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, level := range bots.Levels {
				want := tt.usual
				if level == "hard" || level == "insane" {
					want = tt.weighed
				}
				brain := Neutral(bots.Game{Content: set(t), Nation: tt.nation, Level: level})
				if got := answers(t, brain, asks(t, tt.nation, tt.event, tt.stock...)); !slices.Equal(got, []string{tt.event + ": " + want}) {
					t.Errorf("%s answers %q, want %s", level, got, want)
				}
			}
		})
	}
	unknown := calm()
	unknown.HistoricalEvents = &pb.HistoricalEvents{Questions: []*pb.EventQuestion{{Event: "of_a_newer_version", DefaultChoice: "wait"}}}
	if got := answers(t, Neutral(bots.Game{Content: set(t), Nation: "kongo", Level: "hard"}), unknown); !slices.Equal(got, []string{"of_a_newer_version: wait"}) {
		t.Errorf("an event that it does not know gets the answer %q", got)
	}
}

// The answer to a historical event is the player's own. A caretaker leaves it alone, and the default follows in time.
func TestACaretakerAnswersNoHistoricalEvent(t *testing.T) {
	if got := cares(t, caretaker(t), asks(t, "kongo", "french_revolution")); len(got) != 0 {
		t.Errorf("a caretaker does %q", got)
	}
}
