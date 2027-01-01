package match

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

type previewRun = func() (*pb.OrdersPreview, error)

func TestPreview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) {
			c.Preview = func(seat kernel.Seat, request *pb.PreviewOrders) (previewRun, bool, error) {
				switch request.GetNonce() {
				case 1:
					return nil, true, errBroken
				case 2:
					panic("a bug in the copy")
				case 3:
					return func() (*pb.OrdersPreview, error) { return nil, errBroken }, true, nil
				case 4:
					return func() (*pb.OrdersPreview, error) { panic("a bug in the run") }, true, nil
				}
				tick := uint32(c.Simulation.Tick()) //nolint:gosec // A test is short.
				return func() (*pb.OrdersPreview, error) { return &pb.OrdersPreview{Tick: tick}, nil }, seat == 1, nil
			}
		})
		g.clock.advance(TickLength)
		for nonce, want := range map[uint32]error{1: errBroken, 2: ErrPanic, 3: errBroken, 4: ErrPanic} {
			if _, err := g.Preview(t.Context(), 1, &pb.PreviewOrders{Nonce: nonce}); !errors.Is(err, want) {
				t.Errorf("preview %d: %v, want %v", nonce, err, want)
			}
		}
		if _, err := g.Preview(t.Context(), 2, &pb.PreviewOrders{}); !errors.Is(err, ErrNoView) {
			t.Errorf("a seat without a nation: %v", err)
		}
		g.clock.advance(TickLength) // None of that harmed the match.
		g.wantTick(t, 2)
		if got, err := g.Preview(t.Context(), 1, &pb.PreviewOrders{}); err != nil || got.GetTick() != 2 {
			t.Errorf("Preview() = %v, %v", got, err)
		}
		g.stop(t)
		if _, err := g.Preview(t.Context(), 1, &pb.PreviewOrders{}); !errors.Is(err, ErrStopped) {
			t.Errorf("after the end: %v", err)
		}
		blind := newGame(t, nil)
		if _, err := blind.Preview(t.Context(), 1, &pb.PreviewOrders{}); !errors.Is(err, ErrNoView) {
			t.Errorf("a match without previews: %v", err)
		}
		blind.stop(t)
	})
}

// The slow part runs outside the match, and not at all for somebody who has gone.
func TestPreviewDoesNotHoldUpTheMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		hold := make(chan struct{})
		g := newGame(t, func(c *Config) {
			c.Preview = func(_ kernel.Seat, request *pb.PreviewOrders) (previewRun, bool, error) {
				if request.GetNonce() == 1 {
					leave()
				}
				return func() (*pb.OrdersPreview, error) {
					if request.GetNonce() == 1 {
						t.Error("worked out for nobody")
					}
					held(hold)
					return &pb.OrdersPreview{}, nil
				}, true, nil
			}
		})
		if _, err := g.Preview(ctx, 1, &pb.PreviewOrders{Nonce: 1}); !errors.Is(err, context.Canceled) {
			t.Errorf("Preview() = %v", err)
		}
		done := make(chan error, 1)
		go func() { _, err := g.Preview(t.Context(), 1, &pb.PreviewOrders{Nonce: 2}); done <- err }()
		synctest.Wait()
		g.clock.advance(TickLength)
		g.wantTick(t, 1)
		g.stop(t) // Does not wait for it either.
		close(hold)
		if err := wait.Receive(t, time.Minute, "the preview", done); err != nil {
			t.Errorf("a preview that outlived the match: %v", err)
		}
	})
}
