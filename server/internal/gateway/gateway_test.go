package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway/sockettest"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// Most tests run a real match on the real game data in a synctest bubble, over connections in memory. Time
// passes only when every goroutine waits, so tests of time limits are exact and quick, and a goroutine that
// outlives a test makes it fail. A wait for a message needs a limit even so, because the match goes on for ever.

const (
	origin  = "https://play.example"
	matchID = store.MatchID("match-1")
	step    = match.TickLength
	// siteSeed is the seed of the match of a site.
	siteSeed = "sixteen byte seed"
)

var errDatabase = errors.New("the database is gone")

var gameData = sync.OnceValues(func() (*content.Set, error) { return content.Load(os.DirFS("../../../content")) })

// fakeStore keeps tickets and sessions. A ticket is valid for the player and match in it.
type fakeStore struct {
	mu      sync.Mutex
	tickets map[string]store.SocketTicket // By the hash.
	ended   map[store.UserID]bool         // Whose session is over.
	err     error
	chat    fakeChat
	visits  fakeVisits
	log     *fakeLog // Of the only match.
	asked   []store.AgentRequest
}

func (f *fakeStore) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeStore) CommandWithID(_ context.Context, _ store.MatchID, seat int, id store.CommandID) (store.Command, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return store.Command{}, f.err
	}
	f.log.mu.Lock()
	defer f.log.mu.Unlock()
	for _, c := range f.log.stored {
		if c.Seat == seat && c.ID == id {
			return c, nil
		}
	}
	return store.Command{}, store.ErrNotFound
}

func (f *fakeStore) IssueTicket(context.Context, []byte, []byte, store.MatchID, time.Duration) error {
	return errDatabase
}

func (f *fakeStore) RedeemTicket(_ context.Context, ticketHash []byte) (store.SocketTicket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ticket, ok := f.tickets[string(ticketHash)]
	delete(f.tickets, string(ticketHash))
	if f.err == nil && !ok {
		return ticket, store.ErrNotFound
	}
	return ticket, f.err
}

func (f *fakeStore) SessionUser(_ context.Context, session []byte, _ time.Time) (store.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil && f.ended[store.UserID(session)] {
		return store.User{}, store.ErrNotFound
	}
	return store.User{ID: store.UserID(session)}, f.err
}

// fakeLog is the command log. It can be held up.
type fakeLog struct {
	mu     sync.Mutex
	stored []store.Command
	refuse bool
	hold   chan struct{} // The log waits until it is closed, unless it is nil.
}

func (l *fakeLog) SaveCommands(_ context.Context, commands []store.Command) (saved []int64, err error) {
	if l.hold != nil {
		// Ends without a limit: the test closes hold, in a bubble.
		<-l.hold
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.refuse {
		return nil, nil
	}
	for _, c := range commands {
		saved = append(saved, c.Sequence)
		l.stored = append(l.stored, c)
	}
	return saved, nil
}

// fakeRunning is a real match with seats that a test controls.
type fakeRunning struct {
	*match.Match
	mu    sync.Mutex
	seats []store.Seat
}

func (r *fakeRunning) Seats() []store.Seat {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seats
}

func (r *fakeRunning) set(seats []store.Seat) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seats = seats
}

// site is a server with one match, in which alice has seat 1 and bob seat 2.
type site struct {
	t       *testing.T
	gateway *Gateway
	server  *http.Server
	store   *fakeStore
	log     *fakeLog
	game    *state.Match
	match   *fakeRunning
	logs    lockedBuffer
	dial    chan net.Conn
	issued  int
	// stop ends the server and the match together, as a shutdown does, and waits for the sockets.
	stop func()
}

type lockedBuffer struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.String()
}

// inBubble runs a test on a site in a bubble.
func inBubble(t *testing.T, test func(t *testing.T, s *site)) {
	t.Helper()
	inLongBubble(t, wait.BubbleTime, test)
}

// inLongBubble is inBubble for a test that lets more time pass, see wait.LongBubble.
func inLongBubble(t *testing.T, limit time.Duration, test func(t *testing.T, s *site)) {
	t.Helper()
	set, err := gameData()
	if err != nil {
		t.Fatal(err)
	}
	wait.LongBubble(t, limit, func(t *testing.T) {
		s := newSite(t, set, synctest.Wait)
		test(t, s)
		s.stop()
		if len(s.gateway.rooms) != 0 {
			t.Error("a room is kept without a socket")
		}
		if s.gateway.newest[seatKey{matchID, 1}] != nil || s.gateway.newest[seatKey{matchID, 2}] != nil {
			t.Error("a closed socket still has its place")
		}
	})
}

// newSite starts a site. It calls settle, which in a bubble is synctest.Wait, to let the server start.
func newSite(t *testing.T, set *content.Set, settle func()) *site {
	s := &site{
		t: t, store: &fakeStore{tickets: map[string]store.SocketTicket{}, ended: map[store.UserID]bool{}},
		log: &fakeLog{}, dial: make(chan net.Conn),
	}
	var err error
	s.game, err = state.New(state.Config{
		Content: set, Seed: []byte(siteSeed), Seats: map[kernel.Seat]string{1: "venice", 2: "ming_china", 3: "ottoman_empire"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	running, err := match.Start(ctx, match.Config{
		Simulation: s.game, Commands: s.game, Log: s.log, Feed: s.game.Feed, Preview: s.game.PreviewOrders, Try: s.game.Try, Cedes: s.game.Cedes, Journal: s.game.Journal,
		Over:  func(seat kernel.Seat) *pb.GameOver { return match.GameOver(s.game, seat) },
		Ended: func() bool { _, over := s.game.Over(); return over },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.match = &fakeRunning{Match: running, seats: []store.Seat{
		{No: 1, Nation: "venice", User: "alice", Controller: store.ControllerHuman},
		{No: 2, Nation: "ming_china", User: "bob", Controller: store.ControllerHuman},
		{No: 3, Nation: "ottoman_empire", User: "", Controller: store.ControllerBot},
		{No: 4, Nation: "france", User: "dora", Controller: store.ControllerBot}, // Not possible today, but it must not matter.
	}}
	s.store.log = s.log
	s.store.chat = fakeChat{match: s.match, muted: map[store.UserID][]int{}}
	s.gateway = New(Config{
		PublicURL: origin, Store: s.store, Gate: openGate{}, Lobby: nil,
		Running: func(id store.MatchID) (Match, bool) { return s.match, id == matchID },
		Logger:  slog.New(slog.NewTextHandler(&s.logs, nil)),
	})
	mux := http.NewServeMux()
	s.gateway.Register(mux)
	s.server = &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	var work sync.WaitGroup
	work.Go(func() { s.gateway.Run(ctx) })
	work.Go(func() { _ = s.server.Serve(memoryListener{s.dial, ctx}) })
	settle()
	s.stop = func() {
		cancel()
		_ = s.server.Close()
		// In a bubble the limit is on its clock, which the match would move for ever.
		wait.Done(t, time.Minute, "the gateway and its server to stop", work.Wait)
		wait.Receive(t, time.Minute, "the match to stop", running.Done())
	}
	return s
}

type openGate struct{}

func (openGate) RequireSession(auth.SessionHandler) http.HandlerFunc { return http.NotFound }

// memoryListener accepts connections in memory. They have no buffer, so a client that does not read holds
// up the server at once.
type memoryListener struct {
	dial chan net.Conn
	ctx  context.Context //nolint:containedctx // The life of the listener.
}

func (l memoryListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.dial:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}
func (memoryListener) Close() error   { return nil }
func (memoryListener) Addr() net.Addr { return &net.TCPAddr{} }

// ticket returns a new ticket for a player.
func (s *site) ticket(user store.UserID, id store.MatchID) string {
	s.issued++
	ticket := fmt.Sprintf("SECRET%d", s.issued)
	s.store.set(func() {
		s.store.tickets[string(hash(ticket))] = store.SocketTicket{User: user, Match: id, Session: []byte(user)}
	})
	return ticket
}

// handshake is a request for a socket.
type handshake struct {
	path   string
	ticket string
	header http.Header // Origin and others.
}

func (s *site) open(h handshake) (*websocket.Conn, *http.Response, error) {
	client := &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			ours, theirs := net.Pipe()
			select {
			case s.dial <- theirs:
				return ours, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}}
	conn, res, err := websocket.Dial(s.t.Context(), "ws://game.example"+h.path, &websocket.DialOptions{ //nolint:bodyclose // Dial closes it.
		HTTPClient: client, HTTPHeader: h.header, Subprotocols: []string{subprotocol, ticketPrefix + h.ticket},
	})
	if err == nil {
		conn.SetReadLimit(1 << 20)
	}
	return conn, res, err
}

// player is a client.
type player struct {
	t    *testing.T
	conn *websocket.Conn
}

// connect opens a socket without saying anything on it.
func (s *site) connect(user store.UserID) *player {
	s.t.Helper()
	conn, _, err := s.open(handshake{"/ws/matches/" + string(matchID), s.ticket(user, matchID), http.Header{"Origin": {origin}}}) //nolint:bodyclose // As above.
	if err != nil {
		s.t.Fatal(err)
	}
	if conn.Subprotocol() != subprotocol {
		s.t.Errorf("subprotocol %q", conn.Subprotocol())
	}
	return &player{s.t, conn}
}

// join opens a socket and reads up to the first view.
func (s *site) join(user store.UserID) (*player, *pb.ViewSnapshot) {
	s.t.Helper()
	p := s.connect(user)
	p.say(hello(protocolVersion))
	if welcome := p.next().GetWelcome(); welcome.GetProtocolVersion() != protocolVersion {
		s.t.Fatalf("the first message is not a Welcome: %v", welcome)
	}
	snapshot := p.next().GetViewSnapshot()
	if snapshot == nil {
		s.t.Fatal("the first view is not a snapshot")
	}
	return p, snapshot
}

func hello(version uint32) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: version}}}
}

func ping(nonce uint32) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_Ping{Ping: &pb.Ping{Nonce: nonce}}}
}

func commandID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", n) }

// train is a command that is always possible in the player's own province.
func train(n int, province string) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: commandID(n),
		Intention:       &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: province}},
	}}}
}

func (p *player) say(m *pb.ClientMessage) {
	p.t.Helper()
	data, err := proto.Marshal(m)
	if err != nil {
		p.t.Fatal(err)
	}
	p.write(websocket.MessageBinary, data)
}

func (p *player) write(kind websocket.MessageType, data []byte) {
	p.t.Helper()
	if err := p.conn.Write(p.t.Context(), kind, data); err != nil {
		p.t.Fatalf("write: %v", err)
	}
}

// patience is how long a client waits for a message, and patienceForEnd for the end of the socket.
const (
	patience       = 30 * time.Second
	patienceForEnd = 3 * time.Minute
)

func (p *player) read(ctx context.Context) (*pb.ServerMessage, error) {
	_, data, err := p.conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	m := &pb.ServerMessage{}
	return m, proto.Unmarshal(data, m)
}

// until reads until found reports true, and returns the last message. It fails if that takes too long.
func (p *player) until(what string, found func(*pb.ServerMessage) bool) (last *pb.ServerMessage) {
	p.t.Helper()
	if err := sockettest.Until(p.t.Context(), patience, what, p.read, func(m *pb.ServerMessage) bool { last = m; return found(m) }); err != nil {
		p.t.Fatal(err)
	}
	return last
}

// next returns the next message, but skips the history of the chat, which may come at any time after the Welcome.
func (p *player) next() *pb.ServerMessage {
	p.t.Helper()
	return p.until("the next message", func(m *pb.ServerMessage) bool { return m.GetChatHistory() == nil })
}

// result reads until the next result of a command.
func (p *player) result() *pb.CommandResult {
	p.t.Helper()
	return p.until("the result of a command", func(m *pb.ServerMessage) bool { return m.GetCommandResult() != nil }).GetCommandResult()
}

func (p *player) wantResult(n int, code pb.CommandResultCode, tick uint32) {
	p.t.Helper()
	want := &pb.CommandResult{ClientCommandId: commandID(n), Code: code, Tick: tick}
	if got := p.result(); !proto.Equal(got, want) {
		p.t.Errorf("result %v, want %v", got, want)
	}
}

// wantClosed reads until the server closes, checks the reason and returns how long it took.
func (p *player) wantClosed(want closing) time.Duration {
	p.t.Helper()
	took, _ := p.untilClosed(want)
	return took
}

// untilClosed also returns everything that came before.
func (p *player) untilClosed(want closing) (took time.Duration, before []*pb.ServerMessage) {
	p.t.Helper()
	start := time.Now()
	err := sockettest.Until(p.t.Context(), patienceForEnd, "the end", p.read, func(m *pb.ServerMessage) bool {
		before = append(before, m)
		return false
	})
	if got, ok := errors.AsType[websocket.CloseError](err); !ok || got.Code != want.code || got.Reason != want.text && want != errTooBig {
		p.t.Errorf("closed with %v, want %d %s", err, want.code, want.text)
	}
	return time.Since(start), before
}

func (s *site) province(seat kernel.Seat) string {
	nation, _ := s.game.State().Nation(seat)
	for p := range s.game.State().World.Provinces() {
		if p.Owner == nation {
			return p.Key
		}
	}
	s.t.Fatal("the nation has no province")
	return ""
}

func TestHandshakeRefusals(t *testing.T) {
	const here = "/ws/matches/" + string(matchID)
	good := http.Header{"Origin": {origin}}
	inBubble(t, func(t *testing.T, s *site) {
		used := s.ticket("alice", matchID)
		conn, _, err := s.open(handshake{here, used, good}) //nolint:bodyclose // Dial closes it.
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.CloseNow()
		for name, tt := range map[string]struct {
			handshake
			status int
			code   string
		}{
			"reused ticket":   {handshake{here, used, good}, 401, "invalid_ticket"},
			"unknown ticket":  {handshake{here, "NONSENSE", good}, 401, "invalid_ticket"},
			"no ticket":       {handshake{here, "", good}, 401, "invalid_ticket"},
			"other match":     {handshake{"/ws/matches/match-2", s.ticket("alice", matchID), good}, 401, "invalid_ticket"},
			"no seat":         {handshake{here, s.ticket("carol", matchID), good}, 401, "invalid_ticket"},
			"nobody":          {handshake{here, s.ticket("", matchID), good}, 401, "invalid_ticket"},
			"bot in the seat": {handshake{here, s.ticket("dora", matchID), good}, 401, "invalid_ticket"},
			"runs elsewhere":  {handshake{"/ws/matches/match-2", s.ticket("alice", "match-2"), good}, 503, "match_not_here"},
			"no origin":       {handshake{here, s.ticket("alice", matchID), nil}, 403, "foreign_origin"},
			"foreign origin":  {handshake{here, s.ticket("alice", matchID), http.Header{"Origin": {"https://evil.example"}}}, 403, "foreign_origin"},
			// The library alone would let this one in.
			"origin of the host": {handshake{here, s.ticket("alice", matchID), http.Header{"Origin": {"http://game.example"}}}, 403, "foreign_origin"},
			"two origins":        {handshake{here, s.ticket("alice", matchID), http.Header{"Origin": {origin, origin}}}, 403, "foreign_origin"},
		} {
			s.wantRefused(name, tt.handshake, tt.status, tt.code)
		}
		// A refused origin must not use up the ticket of the player.
		s.wantRefused("foreign origin", handshake{here, "SECRET2", nil}, 403, "foreign_origin")
		s.store.set(func() { s.store.err = errDatabase })
		s.wantRefused("no database", handshake{here, s.ticket("alice", matchID), good}, 500, "internal")
		s.store.set(func() { s.store.err = nil })

		idle := New(s.gateway.config) // Run was not called.
		mux := http.NewServeMux()
		idle.Register(mux)
		s.server.Handler = mux
		s.wantRefused("not started", handshake{here, s.ticket("alice", matchID), good}, 503, "shutting_down")
		if logs := s.logs.String(); strings.Contains(logs, "SECRET") || strings.Contains(logs, "alice") {
			t.Errorf("a ticket or a player is in the log:\n%s", logs)
		}
	})
}

func (s *site) wantRefused(name string, h handshake, status int, code string) {
	s.t.Helper()
	conn, res, err := s.open(h) //nolint:bodyclose // Dial closes it.
	if err == nil {
		_ = conn.CloseNow()
		s.t.Errorf("%s: got a socket", name)
		return
	}
	if res == nil {
		s.t.Errorf("%s: %v", name, err)
		return
	}
	var body bytes.Buffer
	_, _ = body.ReadFrom(res.Body)
	if res.StatusCode != status || strings.TrimSpace(body.String()) != `{"error":"`+code+`"}` {
		s.t.Errorf("%s: %d %s, want %d %s", name, res.StatusCode, &body, status, code)
	}
}

func TestPlainRequestGetsNoSocket(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "/ws/matches/match-1", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.SetPathValue("id", string(matchID))
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-WebSocket-Protocol", ticketPrefix+s.ticket("alice", matchID))
		w := &recorder{header: http.Header{}}
		s.gateway.accept(w, r)
		if w.status != http.StatusUpgradeRequired {
			t.Errorf("status %d", w.status)
		}
	}) // The bubble also checks that the refused socket is not waited for.
}

type recorder struct {
	header http.Header
	status int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *recorder) WriteHeader(status int)      { r.status = status }

func TestBrokenProtocol(t *testing.T) {
	raw := func(kind websocket.MessageType, data string) func(*player) {
		return func(p *player) { p.write(kind, []byte(data)) }
	}
	say := func(m *pb.ClientMessage) func(*player) { return func(p *player) { p.say(m) } }
	viewport := func(v *pb.SetViewport) func(*player) {
		return say(&pb.ClientMessage{Message: &pb.ClientMessage_SetViewport{SetViewport: v}})
	}
	for name, tt := range map[string]struct {
		joined bool
		send   func(*player)
		want   closing
		after  time.Duration
	}{
		"no hello":              {false, func(*player) {}, errNoHello, helloTimeout},
		"ping before hello":     {false, say(ping(1)), errMalformed, 0},
		"garbage before hello":  {false, raw(websocket.MessageBinary, "\xff"), errMalformed, 0},
		"too big before hello":  {false, raw(websocket.MessageBinary, strings.Repeat("a", maxMessage+1)), errTooBig, 0},
		"second hello":          {true, say(hello(1)), errMalformed, 0},
		"garbage":               {true, raw(websocket.MessageBinary, "\xff"), errMalformed, 0},
		"text":                  {true, raw(websocket.MessageText, ""), errMalformed, 0},
		"empty":                 {true, raw(websocket.MessageBinary, ""), errMalformed, 0},
		"unknown kind":          {true, raw(websocket.MessageBinary, "\xfa\x01\x00"), errMalformed, 0},
		"too big":               {true, raw(websocket.MessageBinary, strings.Repeat("a", maxMessage+1)), errTooBig, 0},
		"command without an ID": {true, say(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{}}}), errMalformed, 0},
		"viewport too wide":     {true, viewport(&pb.SetViewport{Columns: 361, Rows: 1}), errMalformed, 0},
		"viewport past the edge": {true, viewport(&pb.SetViewport{
			NorthRow: 149, Columns: 1, Rows: 2,
		}), errMalformed, 0},
		"unfinished message": {true, func(p *player) {
			w, err := p.conn.Writer(p.t.Context(), websocket.MessageBinary)
			if err != nil {
				p.t.Fatal(err)
			}
			if _, err := w.Write([]byte{1}); err != nil {
				p.t.Fatal(err)
			}
		}, errMalformed, pingEvery + readTimeout}, // The client sends the piece together with its first pong.
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, s *site) {
				var p *player
				if tt.joined {
					p, _ = s.join("alice")
				} else {
					p = s.connect("alice")
				}
				tt.send(p)
				if took := p.wantClosed(tt.want); took != tt.after {
					t.Errorf("closed after %v, want %v", took, tt.after)
				}
			})
		})
	}
}

func TestUnsupportedVersion(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		for _, version := range []uint32{0, 2} {
			p := s.connect("alice")
			p.say(hello(version))
			if got := p.next().GetNotice().GetCode(); got != pb.NoticeCode_NOTICE_CODE_UNSUPPORTED_PROTOCOL_VERSION {
				t.Errorf("notice %v", got)
			}
			p.wantClosed(errVersion)
		}
	})
}

// Views come with every tick, whether something changed or not, and each player gets their own.
func TestViewsAtAFixedPace(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		started := time.Now()
		alice, hers := s.join("alice")
		bob, his := s.join("bob")
		if hers.GetNation() != "venice" || his.GetNation() != "ming_china" || hers.GetSequence() != 1 {
			t.Errorf("alice sees %s from %d, bob %s", hers.GetNation(), hers.GetSequence(), his.GetNation())
		}
		alice.say(&pb.ClientMessage{Message: &pb.ClientMessage_SetViewport{SetViewport: &pb.SetViewport{
			WestColumn: 359, Columns: 360, Rows: 150,
		}}}) // Valid, and changes nothing.
		for n := range uint32(20) {
			for _, p := range []*player{alice, bob} {
				delta := p.next().GetViewDelta()
				if want := (&pb.ViewDelta{Sequence: n + 2, Tick: n + 1}); !proto.Equal(delta, want) {
					t.Fatalf("got %v, want %v", delta, want)
				}
			}
			if at := time.Since(started); at != time.Duration(n+1)*step {
				t.Fatalf("the view of tick %d came after %v", n+1, at)
			}
		}
	})
}

func TestPing(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		for range 3 {
			p.next()
		}
		p.say(ping(7))
		if got := p.next().GetPong(); got.GetNonce() != 7 || got.GetTick() != 3 {
			t.Errorf("pong %v", got)
		}
	})
}

func TestReconnectGetsAFreshSnapshot(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, first := s.join("alice")
		for range 10 {
			p.next()
		}
		_ = p.conn.CloseNow() // The connection is lost.
		// She comes back between two ticks. At the very moment of one, nothing says whether it or she comes first.
		time.Sleep(3*step + step/2)
		p, second := s.join("alice")
		if second.GetSequence() != 1 || second.GetTick() != 13 || len(second.GetHexes()) != len(first.GetHexes()) {
			t.Errorf("snapshot %d of tick %d with %d hexes", second.GetSequence(), second.GetTick(), len(second.GetHexes()))
		}
		for n := range uint32(5) { // Every tick after the snapshot comes once.
			if d, want := p.next().GetViewDelta(), (&pb.ViewDelta{Sequence: n + 2, Tick: n + 14}); !proto.Equal(d, want) {
				t.Errorf("then %v, want %v", d, want)
			}
		}
	})
}

func TestNewestSocketWins(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		bob, _ := s.join("bob")
		older, _ := s.join("alice")
		newer, _ := s.join("alice")
		if took := older.wantClosed(errReplaced); took > step {
			t.Errorf("replaced after %v", took)
		}
		for range 10 {
			newer.next()
			bob.next()
		}
		if err := bob.conn.Close(websocket.StatusNormalClosure, ""); err != nil {
			t.Errorf("a player who leaves got %v", err)
		}
	})
}

func TestCommands(t *testing.T) {
	const (
		accepted = pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED
		invalid  = pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET
	)
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		own, foreign := s.province(1), s.province(2)
		alice.say(train(1, own))
		alice.say(train(1, own)) // Waits already, so one result answers both.
		alice.wantResult(1, accepted, 2)
		if view := alice.next().GetViewDelta(); view.GetTick() != 2 {
			t.Errorf("after the result came %v, want the view of the same tick", view)
		}
		alice.say(train(1, foreign)) // A repeat, whatever is in it.
		alice.wantResult(1, accepted, 0)

		// A foreign province, a hidden one and one that does not exist look the same.
		alice.say(train(2, foreign))
		alice.say(train(3, "atlantis"))
		tick := uint32(s.match.Tick()) + 2 //nolint:gosec // Small.
		alice.wantResult(2, invalid, tick)
		alice.wantResult(3, invalid, tick)

		// Bob can use the same ID, and hears nothing of the commands of alice.
		bob.say(train(1, foreign))
		bob.wantResult(1, accepted, tick+2)
		bob.say(ping(1))
		bob.until("a pong", func(m *pb.ServerMessage) bool {
			if m.GetCommandResult() != nil {
				t.Errorf("bob got %v", m)
			}
			return m.GetPong() != nil
		})
		for _, c := range s.log.stored {
			if c.Source != store.SourceWeb || c.Seat != 1 && c.Seat != 2 {
				t.Errorf("stored %+v", c)
			}
		}

		s.log.mu.Lock()
		s.log.refuse = true
		s.log.mu.Unlock()
		alice.say(train(9, own))
		alice.wantResult(9, pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED, 0)
	})
}

// A result reaches the player on another socket too, if the player asks again.
func TestCommandAcrossAReconnect(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		p, _ := s.join("alice")
		p.say(train(1, s.province(1)))
		synctest.Wait()
		_ = p.conn.CloseNow()
		p, _ = s.join("alice")
		p.say(train(1, s.province(1)))
		p.wantResult(1, pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED, 2)
	})
}

// While the database hangs, a client keeps its views and pongs, and its commands wait in their order.
func TestCommandsWaitForTheDatabase(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		s.log.hold = make(chan struct{})
		for n := range maxUnanswered + 2 {
			p.say(train(n, s.province(1)))
		}
		p.say(train(0, s.province(1))) // Repeats one that waits, so it is no reason to refuse.
		p.say(ping(5))
		for n := range 2 {
			p.wantResult(maxUnanswered+n, pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED, 0)
		}
		if m := p.next(); m.GetPong().GetNonce() != 5 {
			t.Errorf("got %v, want a pong", m)
		}
		for range 10 {
			if m := p.next(); m.GetViewDelta() == nil {
				t.Errorf("got %v, want a view", m)
			}
		}
		close(s.log.hold)
		for n := range maxUnanswered {
			if got := p.result(); got.GetClientCommandId() != commandID(n) || got.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
				t.Errorf("result %d is %v", n, got)
			}
		}
		if !slices.IsSortedFunc(s.log.stored, func(a, b store.Command) int { return bytes.Compare(a.ID[:], b.ID[:]) }) {
			t.Error("the commands were stored in another order")
		}
	})
}

// The match places a command later if storing it took long. The next one must not overtake it.
func TestCommandsKeepTheirOrderAfterALateWrite(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		s.log.hold = make(chan struct{})
		p.say(train(1, s.province(1)))
		p.say(train(2, s.province(1)))
		for range 5 {
			p.next()
		}
		close(s.log.hold)
		first, second := p.result(), p.result()
		if first.GetClientCommandId() != commandID(1) || second.GetClientCommandId() != commandID(2) || first.GetTick() > second.GetTick() {
			t.Errorf("%v ran before %v", first, second)
		}
	})
}

// This is a part of the check of task P3-06. The stalled client takes nothing at all.
func TestStalledClientDoesNotDelayTicks(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		started := time.Now()
		stalled := s.connect("alice")
		stalled.say(hello(protocolVersion))
		bob, _ := s.join("bob")
		for n := range uint32(200) {
			if d := bob.next().GetViewDelta(); d.GetTick() != n+1 || time.Since(started) != time.Duration(n+1)*step {
				t.Fatalf("got %v after %v", d, time.Since(started))
			}
			if n == 40 && s.logs.String() != "" {
				t.Errorf("gave up too early: %s", s.logs.String())
			}
		}
		if !strings.Contains(s.logs.String(), `code=4006 reason="too slow" seconds=13`) {
			t.Errorf("the stalled client is still there: %s", s.logs.String())
		}
		_ = stalled.conn.CloseNow()
	})
}

func TestSlowClientMovesToSnapshots(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, last := s.join("alice")
		sequence, tick, snapshots := last.GetSequence(), last.GetTick(), 0
		for range 60 { // Takes two of the five views a second.
			time.Sleep(500 * time.Millisecond)
			m := p.next()
			if d := m.GetViewDelta(); d != nil {
				if d.GetSequence() != sequence+1 || d.GetTick() != tick+1 {
					t.Fatalf("delta %v after view %d of tick %d", d, sequence, tick)
				}
				sequence, tick = d.GetSequence(), d.GetTick()
				continue
			}
			v := m.GetViewSnapshot()
			if v.GetSequence() != sequence+1 || v.GetTick() <= tick+1 || v.GetNation() != "venice" {
				t.Fatalf("snapshot %d of tick %d after view %d of tick %d", v.GetSequence(), v.GetTick(), sequence, tick)
			}
			sequence, tick = v.GetSequence(), v.GetTick()
			snapshots++
		}
		if snapshots < 5 {
			t.Errorf("%d snapshots", snapshots)
		}
		time.Sleep(20 * time.Second)                             // Now it takes nothing any more.
		if !strings.Contains(s.logs.String(), "socket closed") { // It does not answer pings either.
			t.Errorf("not dropped: %q", s.logs.String())
		}
	})
}

// A client that only sends is dropped, whether it takes its pongs or not.
func TestFloodOfPings(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		data, err := proto.Marshal(ping(1))
		if err != nil {
			t.Fatal(err)
		}
		for range 10 * maxReplies {
			if err := p.conn.Write(t.Context(), websocket.MessageBinary, data); err != nil {
				break
			}
		}
		_ = p.conn.CloseNow()
		synctest.Wait()
		if !strings.Contains(s.logs.String(), "code=4009") {
			t.Errorf("not dropped: %q", s.logs.String())
		}
	})
}

// In a paused match nothing is sent, so only the ping shows that the client is gone.
func TestSilentClient(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		synctest.Wait()
		if err := s.match.Pause(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(pingEvery + pongTimeout + closeTimeout)
		synctest.Wait()
		if !strings.Contains(s.logs.String(), "socket closed") {
			t.Errorf("not dropped: %q", s.logs.String())
		}
		_ = p.conn.CloseNow()
		p, _ = s.join("alice") // The view comes at once, even though no tick does.
		reading := make(chan time.Duration)
		go func() { reading <- p.wantClosed(errMatchStopped) }()
		time.Sleep(time.Minute) // A client that answers stays.
		_ = s.match.Stop()
		if stayed := wait.Receive(t, patienceForEnd+time.Minute, "the end of the socket", reading); stayed != time.Minute {
			t.Errorf("stayed %v", stayed)
		}
	})
}

func TestRightsEndWhileTheSocketIsOpen(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*site)
		want   closing
		within time.Duration
	}{
		"session revoked, account banned or deleted": {func(s *site) {
			s.store.set(func() { s.store.ended["alice"] = true })
		}, errSessionEnded, sessionEvery},
		"a bot takes over": {func(s *site) {
			s.match.set([]store.Seat{{No: 1, User: "alice", Controller: store.ControllerBot}, {No: 2, Nation: "ming_china", User: "bob", Controller: store.ControllerHuman}})
		}, errSeatLost, step},
		"account deleted": {func(s *site) {
			s.match.set([]store.Seat{{No: 1, Controller: store.ControllerBot}, {No: 2, Nation: "ming_china", User: "bob", Controller: store.ControllerHuman}})
		}, errSeatLost, step},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, s *site) {
				alice, _ := s.join("alice")
				bob, _ := s.join("bob")
				s.store.set(func() { s.store.err = errDatabase }) // Not knowing is no reason to close.
				for range 60 {
					alice.next()
					bob.next()
				}
				s.store.set(func() { s.store.err = nil })
				tt.change(s)
				if took := alice.wantClosed(tt.want); took > tt.within {
					t.Errorf("closed after %v, want %v at most", took, tt.within)
				}
				bob.next()
			})
		})
	}
}

// A paused match shows no views, which would notice it otherwise.
func TestTheSeatIsLostInAPausedMatch(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		if err := s.match.Pause(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.match.set(nil)
		if took := p.wantClosed(errSeatLost); took > sessionEvery {
			t.Errorf("closed after %v", took)
		}
	})
}

// Dora takes over the seat of alice while the socket of alice is still open.
func TestANewOwnerMeetsTheSocketOfTheOldOne(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		say := func(body string) {
			bob.say(sendChat(1, aliceNation, body))
			synctest.Wait()
		}
		say("SECRET for alice")
		if err := s.match.Pause(t.Context()); err != nil { // So that no view closes the old socket first.
			t.Fatal(err)
		}
		seats := slices.Clone(s.match.Seats())
		seats[0].User = "dora"
		seats = seats[:3]
		s.match.set(seats)
		s.store.set(func() { s.store.visits.joined = map[store.UserID]int64{"dora": 1} })
		bob.say(sendChat(2, toEverybody, "for those who play"))
		synctest.Wait()
		dora := s.connect("dora")
		dora.say(hello(protocolVersion))
		var read []string
		until := func(what string, done func(m *pb.ServerMessage) bool) {
			dora.until(what, func(m *pb.ServerMessage) bool {
				for _, old := range m.GetChatHistory().GetMessages() {
					read = append(read, old.GetBody())
				}
				if m.GetChatMessage() != nil {
					read = append(read, m.GetChatMessage().GetBody())
				}
				return done(m)
			})
		}
		until("the history", func(m *pb.ServerMessage) bool { return m.GetChatHistory() != nil })
		say("for dora")
		if err := s.match.Resume(t.Context()); err != nil {
			t.Fatal(err)
		}
		_, before := alice.untilClosed(errSeatLost)
		for _, m := range before {
			if body := m.GetChatMessage().GetBody(); body != "" && body != "SECRET for alice" {
				t.Errorf("alice still reads %q", body)
			}
		}
		until("a message", func(m *pb.ServerMessage) bool { return m.GetChatMessage() != nil })
		if want := []string{"for those who play", "for dora"}; !slices.Equal(read, want) {
			t.Errorf("dora reads %q, want %q", read, want)
		}
	})
}

// Even before the next view, a player who lost the seat gives no more orders.
func TestNoCommandsWithoutTheSeat(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		if err := s.match.Pause(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.match.set(nil)
		p.say(train(1, "anywhere"))
		p.wantClosed(errSeatLost)
		if len(s.log.stored) != 0 {
			t.Error("the command was stored")
		}
	})
}

func TestShutdownClosesSockets(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob := s.connect("bob")     // Has not said Hello.
		stalled := s.connect("bob") // Will not say goodbye.
		stalled.say(hello(protocolVersion))
		synctest.Wait()
		var readers sync.WaitGroup
		for _, p := range []*player{alice, bob} {
			readers.Go(func() { p.wantClosed(errGoingAway) })
		}
		start := time.Now()
		s.stop()
		wait.Done(t, patienceForEnd+time.Minute, "the sockets to end", readers.Wait)
		if took := time.Since(start); took > closeTimeout {
			t.Errorf("stopping took %v", took)
		}
		if _, ok := s.gateway.enter(); ok {
			t.Error("a socket got in after the end")
		}
		_ = stalled.conn.CloseNow()
	})
}

func TestMatchEndClosesSockets(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		p, _ := s.join("alice")
		waiting := s.connect("bob")
		if err := s.match.Stop(); err != nil { // A lost lease ends the match in the same way.
			t.Fatal(err)
		}
		p.wantClosed(errMatchStopped)
		waiting.wantClosed(errMatchStopped)
	})
}

// brokenMatch panics or fails where a test wants it to.
type brokenMatch struct {
	*fakeRunning
	attach, submit func() error
}

func (b brokenMatch) Attach(ctx context.Context, seat kernel.Seat, v match.Viewer) (func(), error) {
	if b.attach != nil {
		return nil, b.attach()
	}
	return b.fakeRunning.Attach(ctx, seat, v)
}

func (b brokenMatch) Submit(context.Context, kernel.Seat, store.Source, kernel.CommandID, []byte) (kernel.Receipt, error) {
	return kernel.Receipt{}, b.submit()
}

func TestFailuresEndOnlyTheSocket(t *testing.T) {
	bug := func() error { panic("a bug") }
	for name, tt := range map[string]struct {
		attach, submit func() error
		want           closing
		log            string
	}{
		"panic":                   {nil, bug, errInternal, "a bug"},
		"error":                   {nil, func() error { return kernel.ErrSeat }, errInternal, kernel.ErrSeat.Error()},
		"stopped before a submit": {nil, func() error { return match.ErrStopped }, errMatchStopped, ""},
		"no view":                 {func() error { return match.ErrNoView }, nil, errInternal, match.ErrNoView.Error()},
		"stopped before a view":   {func() error { return match.ErrStopped }, nil, errMatchStopped, ""},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, s *site) {
				s.gateway.config.Running = func(store.MatchID) (Match, bool) {
					return brokenMatch{s.match, tt.attach, tt.submit}, true
				}
				p := s.connect("alice")
				p.say(hello(protocolVersion))
				if tt.submit != nil {
					p.say(train(1, "anywhere"))
				}
				p.wantClosed(tt.want)
				synctest.Wait()
				if !strings.Contains(s.logs.String(), tt.log) {
					t.Errorf("no %q in the log: %s", tt.log, s.logs.String())
				}
			})
		})
	}
}

func TestParseID(t *testing.T) {
	for text, want := range map[string]bool{
		commandID(255):                  true,
		strings.ToUpper(commandID(255)): false,
		"":                              false,
		strings.ReplaceAll(commandID(1), "-", ""): false,
		"0000000-00000-4000-8000-000000000001":    false,
		"g0000000-0000-4000-8000-000000000001":    false,
	} {
		if id, ok := parseID(text); ok != want || ok && formatID(id) != text {
			t.Errorf("parseID(%q) = %v, %v", text, id, ok)
		}
	}
}

// The seed and the hashes of the state would tell everything that is hidden, so no message has them, not even as a part.
func TestNoMessageHasTheSeedOrAHash(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		secrets := map[string][]byte{"seed": []byte(siteSeed)}
		hashNow := func() {
			synctest.Wait() // The match does nothing before the next tick.
			hash, err := s.game.Hash()
			if err != nil {
				t.Fatal(err)
			}
			secrets[fmt.Sprintf("hash of tick %d", s.game.Tick())] = hash[:]
		}
		hashNow()
		var sent [][]byte
		alice := s.connect("alice")
		alice.say(hello(protocolVersion))
		alice.say(ping(1))
		alice.say(train(1, "venice"))
		for len(sent) < 12 {
			hashNow()
			_, data, err := alice.conn.Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			sent = append(sent, data)
		}
		for name, secret := range secrets {
			for _, form := range [][]byte{secret, []byte(hex.EncodeToString(secret)), []byte(base64.StdEncoding.EncodeToString(secret))} {
				if slices.ContainsFunc(sent, func(data []byte) bool { return bytes.Contains(data, form) }) {
					t.Errorf("a message has the %s", name)
				}
			}
		}
	})
}

// Nor may a field be made for them.
func TestNoFieldForTheSeedOrAHash(t *testing.T) {
	seen := map[protoreflect.FullName]bool{}
	var look func(protoreflect.MessageDescriptor)
	look = func(d protoreflect.MessageDescriptor) {
		if seen[d.FullName()] {
			return
		}
		seen[d.FullName()] = true
		for i := range d.Fields().Len() {
			f := d.Fields().Get(i)
			for _, word := range strings.Split(string(f.Name()), "_") {
				if slices.Contains([]string{"seed", "hash", "checksum", "digest"}, word) {
					t.Errorf("%s is sent to players", f.FullName())
				}
			}
			if f.Message() != nil {
				look(f.Message())
			}
		}
	}
	look((&pb.ServerMessage{}).ProtoReflect().Descriptor())
	if len(seen) < 50 {
		t.Errorf("only %d messages, so this looks at too little", len(seen))
	}
}
