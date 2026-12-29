package gateway

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// watcher is a Signals that remembers what it is told.
type watcher struct {
	mu   sync.Mutex
	told []string
}

func (w *watcher) note(what string, match store.MatchID, user store.UserID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.told = append(w.told, fmt.Sprintf("%s %s %s", what, match, user))
}

func (w *watcher) Malformed(match store.MatchID, user store.UserID, _ kernel.Tick) {
	w.note("malformed", match, user)
}

func (w *watcher) InvalidTarget(match store.MatchID, user store.UserID, _ kernel.Tick) {
	w.note("invalid target", match, user)
}

func (w *watcher) want(t *testing.T, list ...string) {
	t.Helper()
	synctest.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.told, list) {
		t.Errorf("told %q, want %q", w.told, list)
	}
	w.told = nil
}

func TestWhatIsReportedAsASign(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		w := &watcher{}
		s.gateway.config.Signals = w
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.say(train(1, s.province(1)))
		alice.wantResult(1, pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED, 2)
		w.want(t)
		alice.say(train(2, s.province(2)))
		alice.wantResult(2, pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET, uint32(s.match.Tick())+2) //nolint:gosec // Small.
		w.want(t, "invalid target match-1 alice")

		// Whoever gives orders for the seat from elsewhere, such as a caretaker, is not the player.
		id, payload, err := EncodeCommand(train(3, "atlantis").GetCommand())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.match.Submit(t.Context(), 1, store.SourceBot, id, payload); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * step)
		w.want(t)

		alice.write(websocket.MessageBinary, []byte{0xff})
		alice.wantClosed(errMalformed)
		w.want(t, "malformed match-1 alice")
		bob.write(websocket.MessageBinary, make([]byte, maxMessage+1))
		bob.wantClosed(errTooBig)
		w.want(t, "malformed match-1 bob")
	})
}

// A message that does not end closes the socket as malformed, but a bad network does that too.
func TestASlowMessageIsNoSign(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		w := &watcher{}
		s.gateway.config.Signals = w
		p, _ := s.join("alice")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		writer, err := p.conn.Writer(ctx, websocket.MessageBinary)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(make([]byte, 10)); err != nil {
			t.Fatal(err)
		}
		if f, ok := writer.(interface{ Flush() error }); ok {
			_ = f.Flush()
		}
		p.wantClosed(errMalformed)
		w.want(t)
	})
}
