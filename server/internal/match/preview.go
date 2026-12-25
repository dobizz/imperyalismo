package match

import (
	"context"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Preview says what the standing orders of a seat would do if they ran now. The seat must come from the session of the
// player. The match only waits for a copy of its state: the orders run on that copy, in the goroutine of the caller, so
// whatever goes wrong there cannot harm the match. An error says more than a player may know.
func (m *Match) Preview(ctx context.Context, seat kernel.Seat, request *pb.PreviewOrders) (*pb.OrdersPreview, error) {
	if m.config.Preview == nil {
		return nil, ErrNoView
	}
	var run func() (*pb.OrdersPreview, error)
	var err error
	if callErr := m.call(ctx, func() {
		err = guard(func() error {
			var ok bool
			var err error
			if run, ok, err = m.config.Preview(seat, request); err == nil && !ok {
				return ErrNoView
			}
			return err
		})
	}); callErr != nil {
		return nil, callErr
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err() // Nobody waits for it any more.
	}
	var preview *pb.OrdersPreview
	err = guard(func() error {
		var err error
		preview, err = run()
		return err
	})
	return preview, err
}
