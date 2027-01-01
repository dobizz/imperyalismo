package gateway

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// testLimits returns limits with a clock that moves only when the test says so.
func testLimits() (l *Limits, pass func(time.Duration)) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return NewLimits(func() time.Time { return now }), func(d time.Duration) { now = now.Add(d) }
}

var aliceSeat = seatKey{matchID, 1}

// spendMessages takes n tokens of seat 1 and checks what each got.
func spendMessages(t *testing.T, l *Limits, n int, want Verdict) {
	t.Helper()
	for i := range n {
		if got := l.Message(matchID, 1); got != want {
			t.Fatalf("message %d of %d got %v, want %v", i+1, n, got, want)
		}
	}
}

func TestMessageBucket(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	spendMessages(t, l, messageBurst, Allowed)
	spendMessages(t, l, excessBurst, Limited)
	spendMessages(t, l, 10, Flooding)

	pass(messageEvery - 1)
	if got := l.Message(matchID, 1); got == Allowed {
		t.Error("a token came too early")
	}
	pass(1)
	spendMessages(t, l, 1, Allowed)
	spendMessages(t, l, 1, Limited) // The excess bucket gained one too.
	spendMessages(t, l, 1, Flooding)

	// Another seat, and the same seat of another match, have buckets of their own.
	for _, key := range []seatKey{{matchID, 2}, {"match-2", 1}} {
		if got := l.Message(key.match, key.seat); got != Allowed {
			t.Errorf("%v: %v", key, got)
		}
	}

	pass(time.Hour) // However long, no more than the burst comes back.
	spendMessages(t, l, messageBurst, Allowed)
	spendMessages(t, l, excessBurst, Limited)
}

// A client that keeps a steady pace above its limit, but not far above it, is never cut off.
func TestSteadyExcessIsOnlyLimited(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	var allowed, limited int
	for range 100_000 {
		pass(messageEvery * 2 / 3) // Half as fast again as allowed.
		switch l.Message(matchID, 1) {
		case Allowed:
			allowed++
		case Limited:
			limited++
		case Flooding:
			t.Fatalf("cut off after %d messages", allowed+limited)
		}
	}
	if limited == 0 || allowed < 60_000 {
		t.Errorf("%d allowed, %d limited", allowed, limited)
	}
}

func TestOpenLimit(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	if wait := l.openWait(aliceSeat); wait != 0 {
		t.Errorf("a new seat waits %v", wait)
	}
	for i := range openBurst {
		if wait := l.open(aliceSeat); wait != 0 {
			t.Fatalf("socket %d waits %v", i+1, wait)
		}
	}
	for range 100 { // Refusals cost nothing.
		if wait := l.open(aliceSeat); wait != openEvery {
			t.Fatalf("waits %v, want %v", wait, openEvery)
		}
	}
	if wait := l.open(seatKey{matchID, 2}); wait != 0 {
		t.Errorf("another seat waits %v", wait)
	}
	pass(openEvery - time.Millisecond)
	if wait := l.openWait(aliceSeat); wait != time.Millisecond {
		t.Errorf("waits %v", wait)
	}
	pass(time.Millisecond)
	if wait := l.open(aliceSeat); wait != 0 {
		t.Errorf("still waits %v", wait)
	}
}

func TestMalformedRepeats(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	for range strikeBurst - 1 {
		l.malformed(aliceSeat)
		pass(time.Second)
	}
	if wait := l.openWait(aliceSeat); wait != 0 {
		t.Errorf("waits %v after %d", wait, strikeBurst-1)
	}
	for range 3 * strikeBurst { // More than the limit do not make the wait longer than one.
		l.malformed(aliceSeat)
	}
	if wait := l.open(aliceSeat); wait != strikeEvery {
		t.Errorf("waits %v, want %v", wait, strikeEvery)
	}
	if wait := l.openWait(seatKey{matchID, 2}); wait != 0 {
		t.Errorf("another seat waits %v", wait)
	}
	spendMessages(t, l, 1, Allowed) // A socket that is open goes on.
	pass(strikeEvery)
	if wait := l.open(aliceSeat); wait != 0 {
		t.Errorf("still waits %v", wait)
	}
	l.malformed(aliceSeat) // The next one blocks again at once.
	if wait := l.openWait(aliceSeat); wait != strikeEvery {
		t.Errorf("waits %v", wait)
	}
}

func TestChatLimit(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	for i := range chatBurst {
		if !l.Chat(matchID, 1) {
			t.Fatalf("message %d has no token", i+1)
		}
	}
	if l.Chat(matchID, 1) {
		t.Error("one too many")
	}
	if !l.Chat(matchID, 2) || !l.Chat("match-2", 1) {
		t.Error("another seat has no bucket of its own")
	}
	spendMessages(t, l, messageBurst, Allowed) // Commands have theirs.
	pass(chatEvery - 1)
	if l.Chat(matchID, 1) {
		t.Error("a token came too early")
	}
	pass(1)
	if !l.Chat(matchID, 1) || l.Chat(matchID, 1) {
		t.Error("want exactly one more")
	}
	pass(chatBurst * chatEvery) // The other buckets are full before this one, which keeps the seat until it is.
	for range chatBurst {
		l.Chat(matchID, 1)
	}
	pass(sweepEvery)
	l.openWait(aliceSeat)
	if len(l.seats) != 0 {
		t.Errorf("%d seats are left", len(l.seats))
	}
}

func TestPreviewLimit(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	for i := range previewBurst {
		if !l.Preview(matchID, 1) {
			t.Fatalf("preview %d has no token", i+1)
		}
	}
	if l.Preview(matchID, 1) {
		t.Error("one too many")
	}
	if !l.Preview(matchID, 2) || !l.Preview("match-2", 1) || !l.Chat(matchID, 1) {
		t.Error("another bucket is empty too")
	}
	pass(previewEvery)
	if !l.Preview(matchID, 1) || l.Preview(matchID, 1) {
		t.Error("want exactly one more")
	}
}

func TestTicketLimit(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	for i := range ticketBurst {
		if wait := l.ticket("alice"); wait != 0 {
			t.Fatalf("ticket %d waits %v", i+1, wait)
		}
	}
	if wait := l.ticket("alice"); wait != ticketEvery {
		t.Errorf("waits %v", wait)
	}
	if wait := l.ticket("bob"); wait != 0 {
		t.Errorf("another player waits %v", wait)
	}
	pass(ticketEvery)
	if wait := l.ticket("alice"); wait != 0 {
		t.Errorf("still waits %v", wait)
	}
}

func TestBucketsAreForgotten(t *testing.T) {
	t.Parallel()
	l, pass := testLimits()
	for seat := range kernel.Seat(16) {
		l.Message("gone", seat+1)
	}
	l.ticket("alice")
	l.open(aliceSeat)
	pass(sweepEvery)
	for range strikeBurst {
		l.malformed(seatKey{matchID, 2})
	}
	l.ticket("bob")
	if len(l.seats) != 1 || len(l.users) != 1 {
		t.Errorf("%d seats and %d players are kept", len(l.seats), len(l.users))
	}
	pass(strikeBurst * strikeEvery)
	l.openWait(aliceSeat) // Looking is enough, and creates nothing.
	if len(l.seats) != 0 || len(l.users) != 0 {
		t.Errorf("%d seats and %d players are left", len(l.seats), len(l.users))
	}
}

// With a clock that stands still, many senders at once get exactly what one would.
func TestLimitsFromManyGoroutines(t *testing.T) {
	t.Parallel()
	l, _ := testLimits()
	var allowed, limited, sockets, tickets atomic.Int64
	var work sync.WaitGroup
	for range 8 {
		work.Go(func() {
			for range messageBurst {
				switch l.Message(matchID, 1) {
				case Allowed:
					allowed.Add(1)
				case Limited:
					limited.Add(1)
				case Flooding:
				}
				if l.open(aliceSeat) == 0 {
					sockets.Add(1)
				}
				if l.ticket("alice") == 0 {
					tickets.Add(1)
				}
				l.openWait(aliceSeat)
				l.malformed(seatKey{matchID, 2})
			}
		})
	}
	wait.Done(t, time.Minute, "the calls to end", work.Wait)
	if allowed.Load() != messageBurst || limited.Load() != excessBurst || sockets.Load() != openBurst || tickets.Load() != ticketBurst {
		t.Errorf("%d allowed, %d limited, %d sockets, %d tickets", allowed.Load(), limited.Load(), sockets.Load(), tickets.Load())
	}
}

func TestSystemClock(t *testing.T) {
	t.Parallel()
	if got := NewLimits(nil).Message(store.MatchID("m"), 1); got != Allowed {
		t.Error(got)
	}
}

// Replies that do not fit end the socket. The rate limits leave a client hardly any way to get there.
func TestNoRoomForAnswers(t *testing.T) {
	s := &socket{out: newOutbox(), unanswered: map[kernel.CommandID]bool{}, match: &benchMatch{}}
	for range maxReplies {
		if !s.out.reply(&pb.ServerMessage{}) {
			t.Fatal("no room")
		}
	}
	command := train(1, "anywhere")
	for name, got := range map[string]error{"pong": s.receive(ping(1)), "limited": s.drop(command), "chat": s.drop(sendChat(1, "", "hi"))} {
		if !errors.Is(got, errTooSlow) {
			t.Errorf("%s: %v", name, got)
		}
	}
	for i := range byte(maxUnanswered) {
		s.unanswered[kernel.CommandID{i + 1}] = true
	}
	if got := s.receive(command); !errors.Is(got, errTooSlow) {
		t.Errorf("full: %v", got)
	}
}
