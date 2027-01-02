package match

import (
	"context"
	"errors"
	"maps"
	"testing"
	"testing/synctest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// News is what the journal of the nation has, which is made from its view alone, and no more than numbers.
func TestNewsComesFromTheJournal(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		siege := once(5, vision.About{Kind: vision.TownBesieged, Nation: "secret", Province: "secret"})
		siege.Going = true
		siege.Spans = append(siege.Spans, vision.Span{From: 9, To: 9, Count: 1})
		merged := once(2, vision.About{Kind: vision.TownLost})
		merged.Spans[0].To, merged.Spans[0].Count = 20, 7 // From both sides of the tick.
		journals := map[kernel.Seat][]vision.Entry{
			1: {
				once(3, vision.About{Kind: vision.WarDeclared, Nation: "a"}), once(4, vision.About{Kind: vision.WarDeclared, Nation: "b"}),
				once(6, vision.About{Kind: vision.WarDeclared, Nation: "c"}), siege, merged,
			},
			2: {once(9, vision.About{Kind: vision.Insolvency})}, // What another nation reads.
		}
		lost := false
		g := newGame(t, func(c *Config) {
			feedAll(c)
			c.Journal = func(seat kernel.Seat) ([]vision.Entry, bool) { j, ok := journals[seat]; return j, ok }
			c.Over = func(seat kernel.Seat) *pb.GameOver {
				if lost && seat == 1 {
					return &pb.GameOver{}
				}
				return nil
			}
		})
		g.clock.advance(TickLength)
		g.wantTick(t, 1)
		for after, want := range map[kernel.Tick]News{
			0: {vision.WarDeclared: 3, vision.TownBesieged: 2, vision.TownLost: 7},
			3: {vision.WarDeclared: 2, vision.TownBesieged: 2},
			5: {vision.WarDeclared: 1, vision.TownBesieged: 1}, // The siege that began before is no news.
			9: {},
		} {
			got, tick, err := g.News(t.Context(), 1, after)
			if err != nil || tick != 1 || !maps.Equal(got, want) {
				t.Errorf("News(%d) = %v, %d, %v, want %v", after, got, tick, err, want)
			}
		}

		detach := g.attach(t, 1, &eye{})
		if _, _, err := g.News(t.Context(), 1, 0); !errors.Is(err, ErrNotAway) {
			t.Errorf("while the player is there: %v", err)
		}
		for range 4 {
			g.clock.advance(TickLength)
			synctest.Wait()
		}
		detach()
		if got, tick, err := g.News(t.Context(), 1, 0); err != nil || tick != 5 || got[vision.WarDeclared] != 1 {
			t.Errorf("after a visit that nobody has saved yet: %v, %d, %v", got, tick, err)
		}
		if _, _, err := g.News(t.Context(), 9, 0); !errors.Is(err, ErrNoView) {
			t.Errorf("a seat without a nation: %v", err)
		}
		lost = true
		if _, _, err := g.News(t.Context(), 1, 0); !errors.Is(err, ErrGameOver) {
			t.Errorf("a nation that has lost: %v", err)
		}
		g.stop(t)
		if _, _, err := g.News(context.Background(), 1, 0); !errors.Is(err, ErrStopped) {
			t.Errorf("after the end: %v", err)
		}
		blind := newGame(t, nil)
		if _, _, err := blind.News(t.Context(), 1, 0); !errors.Is(err, ErrNoView) {
			t.Errorf("a match without journals: %v", err)
		}
		blind.stop(t)
	})
}
