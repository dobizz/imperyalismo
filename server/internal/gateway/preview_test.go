package gateway

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const (
	previewDone = pb.PreviewResultCode_PREVIEW_RESULT_CODE_DONE
	previewBusy = pb.PreviewResultCode_PREVIEW_RESULT_CODE_BUSY
)

func askPreview(nonce uint32) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_PreviewOrders{PreviewOrders: &pb.PreviewOrders{Nonce: nonce}}}
}

func (p *player) wantPreview(nonce uint32, code pb.PreviewResultCode) *pb.OrdersPreview {
	p.t.Helper()
	got := p.until("a preview", func(m *pb.ServerMessage) bool { return m.GetOrdersPreview() != nil }).GetOrdersPreview()
	if got.GetNonce() != nonce || got.GetCode() != code {
		p.t.Errorf("preview %v, want number %d with %v", got, nonce, code)
	}
	return got
}

// slowPreviews is a match whose previews wait until hold is closed, or fail.
type slowPreviews struct {
	*fakeRunning
	hold   chan struct{}
	err    error
	worked *atomic.Int32
}

func (m slowPreviews) Preview(ctx context.Context, seat kernel.Seat, request *pb.PreviewOrders) (*pb.OrdersPreview, error) {
	m.worked.Add(1)
	select {
	case <-m.hold:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if m.err != nil {
		return nil, m.err
	}
	return m.fakeRunning.Preview(ctx, seat, request)
}

func (s *site) slowPreviews(err error) slowPreviews {
	m := slowPreviews{s.match, make(chan struct{}), err, &atomic.Int32{}}
	s.gateway.config.Running = func(store.MatchID) (Match, bool) { return m, true }
	return m
}

func TestPreviewFromTheMatch(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		before, err := s.game.Hash()
		if err != nil {
			t.Fatal(err)
		}
		m := askPreview(7)
		m.GetPreviewOrders().Draft = &pb.PutRule{} // Without a kind.
		p.say(m)
		p.wantPreview(7, pb.PreviewResultCode_PREVIEW_RESULT_CODE_MALFORMED)
		p.say(askPreview(8))
		if got := p.wantPreview(8, previewDone); len(got.GetRules()) != 0 {
			t.Errorf("rules of a nation without any: %v", got)
		}
		synctest.Wait()
		if after, err := s.game.Hash(); err != nil || after != before {
			t.Errorf("a preview changed the match, or %v", err)
		}
		if len(s.log.stored) != 0 {
			t.Error("a preview is in the command log")
		}
	})
}

func TestOnePreviewAtATime(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		m := s.slowPreviews(nil)
		alice, _ := s.join("alice")
		alice.say(askPreview(1))
		alice.say(askPreview(2))
		alice.wantPreview(2, previewBusy)
		alice.say(ping(1)) // Reading goes on meanwhile.
		alice.pong(1)
		bob, _ := s.join("bob")
		bob.say(askPreview(3))
		synctest.Wait()
		if len(s.gateway.previews) != maxPreviews {
			t.Errorf("%d previews run", len(s.gateway.previews))
		}
		if s.gateway.beginPreview(seatKey{"match-2", 1}) {
			t.Error("the server takes more than its limit")
		}
		close(m.hold)
		alice.wantPreview(1, previewDone)
		bob.wantPreview(3, previewDone)
		synctest.Wait()
		if len(s.gateway.previews) != 0 {
			t.Error("a preview still has its place")
		}
	})
}

func TestTooManyPreviews(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		p, _ := s.join("alice")
		for n := range uint32(previewBurst) {
			p.say(askPreview(n))
			p.wantPreview(n, previewDone)
			synctest.Wait() // Its place is free again.
		}
		p.say(askPreview(10))
		p.wantPreview(10, previewBusy)
		time.Sleep(previewEvery)
		p.say(askPreview(11))
		p.wantPreview(11, previewDone)

		p.send(messageBurst, ping(1)) // Without a token for any message there is an answer too.
		p.say(askPreview(12))
		p.wantPreview(12, previewBusy)
	})
}

func TestPreviewOfAPlayerWhoLeaves(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		m := s.slowPreviews(nil)
		p, _ := s.join("alice")
		p.say(askPreview(1))
		synctest.Wait()
		if m.worked.Load() != 1 {
			t.Fatal("no preview runs")
		}
		_ = p.conn.CloseNow()
		synctest.Wait()
		if len(s.gateway.previews) != 0 {
			t.Error("the preview of a closed socket goes on")
		}
		if strings.Contains(s.logs.String(), "preview failed") {
			t.Errorf("logged: %s", s.logs.String())
		}
	})
}

func TestPreviewDuringAShutdown(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		s.slowPreviews(nil)
		p, _ := s.join("alice")
		p.say(askPreview(1))
		synctest.Wait()
		closed := make(chan struct{})
		go func() { defer close(closed); p.wantClosed(errGoingAway) }()
		s.stop() // Would hang if a preview did.
		wait.Receive(t, patienceForEnd+time.Minute, "the end of the socket", closed)
	})
}

func TestPreviewFails(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		m := s.slowPreviews(errors.New("a secret of the match"))
		close(m.hold)
		p, _ := s.join("alice")
		p.say(askPreview(1))
		got := p.wantPreview(1, pb.PreviewResultCode_PREVIEW_RESULT_CODE_FAILED)
		if strings.Contains(got.String(), "secret") || !strings.Contains(s.logs.String(), "a secret of the match") {
			t.Errorf("answer %v, log %s", got, s.logs.String())
		}
		p.say(ping(1)) // The socket goes on.
		p.pong(1)
	})
	inBubble(t, func(_ *testing.T, s *site) {
		close(s.slowPreviews(match.ErrStopped).hold)
		p, _ := s.join("alice")
		p.say(askPreview(1))
		p.wantClosed(errMatchStopped)
	})
}

func TestNoPreviewWithoutTheSeat(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		m := s.slowPreviews(nil)
		p, _ := s.join("alice")
		s.match.set(nil)
		p.say(askPreview(1))
		p.wantClosed(errSeatLost)
		if m.worked.Load() != 0 {
			t.Error("a preview for somebody without the seat")
		}
	})
}
