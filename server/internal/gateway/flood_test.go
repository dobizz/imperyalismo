package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// send writes n messages.
func (p *player) send(n int, m *pb.ClientMessage) {
	p.t.Helper()
	for range n {
		p.say(m)
	}
}

// pong reads until the answer to a ping.
func (p *player) pong(nonce uint32) {
	p.t.Helper()
	p.until(fmt.Sprintf("pong %d", nonce), func(m *pb.ServerMessage) bool { return m.GetPong().GetNonce() == nonce })
}

func TestCommandsWithoutAToken(t *testing.T) {
	const (
		accepted = pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED
		limited  = pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED
	)
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.send(messageBurst, ping(1)) // No time passes, so the bucket gains nothing.
		alice.say(train(1, s.province(1)))
		alice.say(ping(2)) // Gets no answer.
		alice.say(&pb.ClientMessage{Message: &pb.ClientMessage_SetViewport{SetViewport: &pb.SetViewport{Columns: 1, Rows: 1}}})
		alice.wantResult(1, limited, 0)
		synctest.Wait()
		if len(s.log.stored) != 0 {
			t.Error("a command without a token reached the match")
		}

		// A new connection does not fill the bucket, and the other seat has its own.
		alice, _ = s.join("alice")
		alice.say(train(1, s.province(1)))
		alice.wantResult(1, limited, 0)
		bob.say(train(1, s.province(2)))
		bob.wantResult(1, accepted, 2)

		time.Sleep(messageEvery) // The same ID may be sent again.
		alice.say(train(1, s.province(1)))
		alice.say(train(1, s.province(1))) // Has no token, but its result is to come, so it gets no other.
		result := alice.until("the result", func(m *pb.ServerMessage) bool {
			if m.GetPong() != nil {
				t.Errorf("a pong without a token: %v", m)
			}
			return m.GetCommandResult() != nil
		}).GetCommandResult()
		if result.GetCode() != accepted {
			t.Errorf("result %v", result)
		}
	})
}

// A client that reconnects and sends all that waits for an answer is not limited, even after busy clicking.
func TestHonestBurstIsNotLimited(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		for round := range 3 {
			p, _ := s.join("alice")
			for n := range maxUnanswered {
				p.say(train(round*maxUnanswered+n, s.province(1)))
			}
			for range maxUnanswered {
				if r := p.result(); r.GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED {
					t.Fatalf("round %d: %v", round, r)
				}
			}
			_ = p.conn.CloseNow()
		}
	})
}

func TestMalformedWithoutAToken(t *testing.T) {
	for name, m := range map[string]*pb.ClientMessage{
		"second hello": hello(1),
		"bad ID":       {Message: &pb.ClientMessage_Command{Command: &pb.Command{}}},
		"bad viewport": {Message: &pb.ClientMessage_SetViewport{SetViewport: &pb.SetViewport{}}},
		"nothing":      {},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(_ *testing.T, s *site) {
				p, _ := s.join("alice")
				p.send(messageBurst, ping(1))
				p.say(m)
				p.wantClosed(errMalformed)
			})
		})
	}
	t.Run("garbage", func(t *testing.T) {
		inBubble(t, func(_ *testing.T, s *site) {
			p, _ := s.join("alice")
			p.send(messageBurst, ping(1))
			p.write(websocket.MessageBinary, []byte{0xff})
			p.wantClosed(errMalformed)
		})
	})
}

func TestFloodIsCutOff(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		p.send(messageBurst+excessBurst, ping(1))
		synctest.Wait()
		if s.logs.String() != "" {
			t.Fatalf("closed too early: %s", s.logs.String())
		}
		p.say(ping(1))
		p.wantClosed(errFlooding)

		// Coming back does not help until the buckets have gained something.
		p, _ = s.join("alice")
		p.say(ping(1))
		p.wantClosed(errFlooding)
		time.Sleep(time.Minute)
		p, _ = s.join("alice")
		p.say(ping(3))
		p.pong(3)
	})
}

// Browsers send no pings of the WebSocket protocol, but every one costs an answer, so they cost tokens too.
func TestFloodOfProtocolPings(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		closed := make(chan struct{})
		go func() { defer close(closed); p.wantClosed(errFlooding) }()
		answered := 0
		for range messageBurst + excessBurst + 100 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			if p.conn.Ping(ctx) == nil {
				answered++
			}
			cancel()
		}
		wait.Receive(t, patienceForEnd+time.Minute, "the end of the flooding socket", closed)
		if answered < messageBurst || answered > messageBurst+10 {
			t.Errorf("%d pings were answered", answered)
		}
	})
}

func (s *site) handshake(user string) handshake {
	return handshake{"/ws/matches/" + string(matchID), s.ticket(store.UserID(user), matchID), http.Header{"Origin": {origin}}}
}

func (s *site) wantTooMany(h handshake, retryAfter string) {
	s.t.Helper()
	conn, res, err := s.open(h) //nolint:bodyclose // Dial closes it.
	if err == nil {
		_ = conn.CloseNow()
		s.t.Fatal("got a socket")
	}
	if res == nil {
		s.t.Fatal(err)
	}
	var body bytes.Buffer
	_, _ = body.ReadFrom(res.Body)
	if res.StatusCode != http.StatusTooManyRequests || strings.TrimSpace(body.String()) != `{"error":"rate_limited"}` ||
		res.Header.Get("Retry-After") != retryAfter {
		s.t.Errorf("%d %s, Retry-After %q, want 429 after %s", res.StatusCode, &body, res.Header.Get("Retry-After"), retryAfter)
	}
}

func TestSocketsCannotBeOpenedOverAndOver(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		for range openBurst {
			p := s.connect("alice")
			_ = p.conn.CloseNow()
		}
		s.wantTooMany(s.handshake("alice"), "3")
		time.Sleep(time.Second / 2)
		s.wantTooMany(s.handshake("alice"), "3") // Rounded up to whole seconds.
		// An invalid ticket is refused as for everybody else, and another seat goes on.
		s.wantRefused("unknown ticket", handshake{"/ws/matches/match-1", "NONSENSE", http.Header{"Origin": {origin}}}, 401, "invalid_ticket")
		bob := s.connect("bob")
		_ = bob.conn.CloseNow()
		time.Sleep(openEvery)
		p, _ := s.join("alice")
		_ = p.conn.CloseNow()
	})
}

func TestRepeatedMalformedInputKeepsTheSeatOut(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		for n := range strikeBurst {
			p, _ := s.join("alice")
			if n == 0 {
				p.write(websocket.MessageBinary, make([]byte, maxMessage+1)) // Too big counts too.
				p.wantClosed(errTooBig)
			} else {
				p.write(websocket.MessageBinary, []byte{0xff})
				p.wantClosed(errMalformed)
			}
			synctest.Wait()
		}
		s.wantTooMany(s.handshake("alice"), "60")
		bob, _ := s.join("bob")
		_ = bob.conn.CloseNow()
		time.Sleep(strikeEvery)
		p, _ := s.join("alice")
		_ = p.conn.CloseNow()
	})
}

// The same for a client that takes nothing, sends more than the limit and hangs up. The server cannot send a view then either,
// and which of the two it notices first must not matter: every one of these sockets counts.
func TestHangingUpAfterAnOversizedMessageDoesNotHelp(t *testing.T) {
	inLongBubble(t, 2*time.Hour, func(t *testing.T, s *site) {
		for range 10 {
			for range strikeBurst {
				p, _ := s.join("alice")
				// The server never reads the end, so writing it does not end by itself. Meanwhile a view is due.
				ctx, cancel := context.WithTimeout(t.Context(), step+step/2)
				_ = p.conn.Write(ctx, websocket.MessageBinary, make([]byte, 2*maxMessage))
				cancel()
				_ = p.conn.CloseNow()
				synctest.Wait()
			}
			// Not exactly a minute, because the clock went on while the messages were sent.
			if s.gateway.config.Limits.openWait(seatKey{matchID, 1}) < strikeEvery/2 {
				t.Fatal("the seat may open another socket")
			}
			time.Sleep(strikeBurst * strikeEvery)
		}
	})
}

func (g *Gateway) running() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ctx != nil
}

// One seat sends and reconnects as fast as it can, while the delay of another is measured. This runs on the
// real clock, unlike the other tests, because it is about real time.
//
// The bounds are wide, so that a slow machine does not fail: what a flood does without limits is measured
// in seconds. That the sockets are cut off, and how many there were, shows that the flood was held back. So
// few of its commands reach the match, if any: a socket may close before the match has taken one.
func TestFloodLeavesOthersTheirLatency(t *testing.T) {
	set, err := gameData()
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t, set, func() {})
	wait.Until(t, 30*time.Second, "the gateway to run", s.gateway.running)
	t.Cleanup(s.stop)
	bob, _ := s.join("bob")
	nonce := uint32(0)
	measure := func(until func() bool) (median, high time.Duration) {
		t.Helper()
		var times []time.Duration
		// At most 60, so that bob stays within the limit.
		// Ends without a limit: 60 pongs are enough, and the wait for each has one.
		for len(times) < 30 || len(times) < 60 && !until() {
			nonce++
			start := time.Now()
			bob.say(ping(nonce))
			bob.pong(nonce)
			times = append(times, time.Since(start))
			time.Sleep(20 * time.Millisecond)
		}
		slices.Sort(times)
		return times[len(times)/2], times[len(times)*9/10]
	}
	calm, calmHigh := measure(func() bool { return true })

	start := time.Now()
	stop := make(chan struct{})
	refused := make(chan struct{}) // Closed once a handshake was refused.
	var work sync.WaitGroup
	var cutOff, sockets int
	work.Go(func() { cutOff, sockets = s.flood(stop, refused) })
	under, underHigh := measure(func() bool {
		select {
		case <-refused:
			return true
		default:
			return false
		}
	})
	close(stop)
	wait.Done(t, time.Minute, "the flood to end", work.Wait)
	took := time.Since(start)

	t.Logf("median %v then %v, 9 in 10 within %v then %v; %d sockets, %d cut off", calm, under, calmHigh, underHigh, sockets, cutOff)
	if under > 4*calm+250*time.Millisecond || underHigh > 4*calmHigh+time.Second {
		t.Errorf("the delay went from %v to %v, and for 9 in 10 from %v to %v", calm, under, calmHigh, underHigh)
	}
	if cutOff == 0 || sockets > openBurst+int(took/openEvery)+1 {
		t.Errorf("%d sockets in %v, %d cut off", sockets, took, cutOff)
	}
	s.log.mu.Lock()
	defer s.log.mu.Unlock()
	if n, most := len(s.log.stored), messageBurst+int(took/messageEvery)+1; n > most {
		t.Errorf("%d commands reached the match in %v, want at most %d", n, took, most)
	}
}

// flood opens sockets for alice and sends commands as fast as it can, until stop is closed. It returns how
// many sockets it got and how many of them were closed for flooding.
func (s *site) flood(stop, refused chan struct{}) (cutOff, sockets int) {
	var once sync.Once
	// Ends without a limit: the test closes stop.
	for sent := 0; ; {
		select {
		case <-stop:
			return cutOff, sockets
		default:
		}
		h := handshake{"/ws/matches/" + string(matchID), fmt.Sprintf("FLOOD%d-%d", sockets, time.Now().UnixNano()), http.Header{"Origin": {origin}}}
		s.store.set(func() {
			s.store.tickets[string(hash(h.ticket))] = store.SocketTicket{User: "alice", Match: matchID, Session: []byte("alice")}
		})
		conn, _, err := s.open(h) //nolint:bodyclose // Dial closes it.
		if err != nil {
			once.Do(func() { close(refused) })
			time.Sleep(time.Millisecond)
			continue
		}
		sockets++
		closed := make(chan error)
		go func() {
			for {
				if _, _, err := conn.Read(s.t.Context()); err != nil {
					closed <- err
					return
				}
			}
		}()
		message := hello(protocolVersion)
		for {
			data, err := proto.Marshal(message)
			if err != nil || conn.Write(s.t.Context(), websocket.MessageBinary, data) != nil {
				break
			}
			sent++
			message = train(sent, "atlantis")
			select {
			case <-stop:
				_ = conn.CloseNow()
			default:
			}
		}
		_ = conn.CloseNow()
		// Ends without a limit: the line above closes the connection, which ends the reading.
		if got, ok := errors.AsType[websocket.CloseError](<-closed); ok && got.Code == errFlooding.code {
			cutOff++
		}
	}
}

// signedIn lets every request in as one player.
type signedIn store.UserID

func (u signedIn) RequireSession(next auth.SessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, store.User{ID: store.UserID(u)}, []byte(u)) }
}

// lobbyOfOne knows one running match, in which alice has seat 1.
type lobbyOfOne struct{}

func (lobbyOfOne) Match(_ context.Context, _ store.UserID, id string) (store.Match, error) {
	if id != string(matchID) {
		return store.Match{}, store.ErrNotFound
	}
	return store.Match{ID: matchID, Status: store.StatusRunning, Seats: []store.Seat{
		{No: 1, User: "alice", Controller: store.ControllerHuman},
	}}, nil
}

// The answer to the request for a ticket is where a page learns that its seat may not open a socket yet.
func TestTicketWhileTheSeatMayNotOpen(t *testing.T) {
	t.Parallel()
	limits, pass := testLimits()
	g := New(Config{Gate: signedIn("alice"), Lobby: lobbyOfOne{}, Store: &fakeStore{}, Limits: limits})
	mux := http.NewServeMux()
	g.Register(mux)
	ask := func(id string, status int, retryAfter string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/matches/"+id+"/ticket", nil))
		if got := w.Header().Get("Retry-After"); w.Code != status || got != retryAfter {
			t.Errorf("%s: %d %s, Retry-After %q, want %d and %q", id, w.Code, w.Body, got, status, retryAfter)
		}
	}
	// The store of these tests issues no tickets, so 500 means that no limit stood in the way.
	ask("match-1", 500, "")
	for range openBurst {
		limits.open(aliceSeat)
	}
	ask("match-1", 429, "3")
	ask("match-2", 404, "") // Says nothing about another match.
	pass(openEvery)
	ask("match-1", 500, "")

	for range strikeBurst {
		limits.malformed(aliceSeat)
	}
	ask("match-1", 429, "60")
	pass(strikeEvery)
	ask("match-1", 500, "")
}
