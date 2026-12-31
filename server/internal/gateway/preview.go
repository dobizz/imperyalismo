package gateway

import (
	"errors"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
)

// maxPreviews is how many previews of standing orders, and tries of the orders of agents, this server works out at the same
// time, for all matches. One takes a core for some hundredths of a second, which the matches need too.
const maxPreviews = 2

// preview answers what the standing orders of the player would do now. It is not a command: the match does not change,
// and nothing of it is kept. Nobody waits for the work here, so reading goes on.
func (s *socket) preview(request *pb.PreviewOrders) error {
	if !s.gateway.config.Limits.Preview(s.ticket.Match, s.seat) || !s.gateway.beginPreview(s.key()) {
		return s.refusePreview(request.GetNonce())
	}
	s.start(func() error {
		defer s.gateway.endPreview(s.key())
		if !s.controlsSeat() {
			return errSeatLost
		}
		preview, err := s.match.Preview(s.ctx, s.seat, request)
		switch {
		case s.ctx.Err() != nil || errors.Is(err, match.ErrNoView):
			return nil // The player is gone or has lost, and the answer with them.
		case errors.Is(err, match.ErrStopped):
			return errMatchStopped
		case err != nil:
			s.gateway.config.Logger.Error("preview failed", "match", string(s.ticket.Match), "error", err)
			preview = &pb.OrdersPreview{Code: pb.PreviewResultCode_PREVIEW_RESULT_CODE_FAILED}
		}
		preview.Nonce = request.GetNonce()
		return s.answerPreview(preview)
	})
	return nil
}

func (s *socket) refusePreview(nonce uint32) error {
	return s.answerPreview(&pb.OrdersPreview{Nonce: nonce, Code: pb.PreviewResultCode_PREVIEW_RESULT_CODE_BUSY})
}

func (s *socket) answerPreview(preview *pb.OrdersPreview) error {
	if !s.out.reply(&pb.ServerMessage{Message: &pb.ServerMessage_OrdersPreview{OrdersPreview: preview}}) {
		return errTooSlow
	}
	return nil
}

// beginPreview takes a place for a preview, if there is one and the seat has no other. A new connection does not help,
// because the one of the old connection still counts.
func (g *Gateway) beginPreview(key seatKey) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.previews[key] || len(g.previews) >= maxPreviews {
		return false
	}
	g.previews[key] = true
	return true
}

func (g *Gateway) endPreview(key seatKey) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.previews, key)
}
