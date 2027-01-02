package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/match/ruleset"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/testdb"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// An arena is the whole server of this command, with a database of its own, for the attacks in hostile_test.go. Nothing in it
// is replaced but the network, the clock and the cost of archers: connections are in memory, and time passes only when nobody has anything to do.
// So minutes of a match take seconds, a slow computer changes nothing, and goroutines that are left behind make the test
// fail. The database is a real one: while somebody waits for it, time stands still.
//
// With HOSTILE_CLOCK=real, which `make hostile` uses for its last part, the clock is real too, and the connections are TCP.
type arena struct {
	t      *testing.T
	app    *app
	set    *content.Set
	data   *store.Store
	public net.Addr
	client *http.Client
	// connect opens a connection for an attack that no HTTP client would make.
	connect func(ctx context.Context) (net.Conn, error)
	// issuer is where the tokens of agents come from. It is outside of the arena, like the database.
	issuer   *mcptest.Issuer
	logs     lockedBuffer
	stop     func()
	started  time.Time
	fakeTime bool

	// The match under attack has alice, mallory and a bot. The other one has bob and carol, and mallory has no seat in it.
	alice, mallory, bob, carol *player
	attacked, other            store.Match
	honest                     []*witness
}

// arenaAgents is the address of the endpoint for agents, as far as tokens know.
const arenaAgents = "http://localhost:8080/mcp"

// arenaTime is long enough for whatever has to happen, on a real clock too.
const arenaTime = 2 * time.Minute

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// pipes is a listener whose connections are in memory.
type pipes struct {
	net.Listener // Closed, only for its address.
	conns        chan net.Conn
	closed       chan struct{}
	once         sync.Once
}

func (p *pipes) Accept() (net.Conn, error) {
	select {
	case c := <-p.conns:
		return c, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *pipes) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}

func (p *pipes) dial(ctx context.Context) (net.Conn, error) {
	ours, theirs := net.Pipe()
	select {
	case p.conns <- theirs:
		return ours, nil
	case <-p.closed:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func inMemory(t *testing.T, e *endpoint) *pipes {
	t.Helper()
	if err := e.listener.Close(); err != nil {
		t.Fatal(err)
	}
	p := &pipes{Listener: e.listener, conns: make(chan net.Conn), closed: make(chan struct{})}
	e.listener = p
	return p
}

// writeLimit is for a write that nobody may ever read.
func writeLimit(t *testing.T) (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.Context(), 100*time.Millisecond)
}

// realClock reports whether time passes as usual, and connections are TCP.
func realClock() bool { return os.Getenv("HOSTILE_CLOCK") == "real" }

// inArena runs a test in an arena, and after it the checks of every attack.
func inArena(t *testing.T, test func(t *testing.T, a *arena)) {
	t.Helper()
	inEmptyArena(t, func(t *testing.T, a *arena) {
		a.alice, a.mallory, a.bob, a.carol = a.player("alice"), a.player("mallory"), a.player("bob"), a.player("carol")
		a.attacked = a.start([]*player{a.alice, a.mallory}, "easy")
		a.other = a.start([]*player{a.bob, a.carol})
		a.honest = []*witness{a.watch(a.alice, a.attacked), a.watch(a.bob, a.other)}
		a.settle()
		before := runtime.NumGoroutine()
		test(t, a)
		a.check(before)
	})
}

// inEmptyArena starts a server without matches.
func inEmptyArena(t *testing.T, test func(t *testing.T, a *arena)) {
	t.Helper()
	inArenaWith(t, wait.BubbleTime, quickContent(t), test)
}

// inArenaWith is inEmptyArena with another limit, see wait.LongBubble, and another copy of the game data.
func inArenaWith(t *testing.T, limit time.Duration, contentDir string, test func(t *testing.T, a *arena)) {
	t.Helper()
	databaseURL, issuer := migrated(t), mcptest.NewIssuer()
	t.Cleanup(issuer.Close)
	run := func(t *testing.T) {
		a := &arena{t: t, issuer: issuer, fakeTime: !realClock()}
		cfg := testConfig()
		cfg.DatabaseURL, cfg.ContentDir = config.Secret(databaseURL), contentDir
		cfg.MCPURL, cfg.OIDCIssuer = arenaAgents, issuer.URL
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var err error
		if a.set, err = loadContent(cfg.ContentDir); err != nil {
			t.Fatal(err)
		}
		if a.app, err = newApp(ctx, cfg, telemetry.NewLogger(&a.logs)); err != nil {
			t.Fatal(err)
		}
		a.data, a.public = store.New(a.app.db), a.app.public.listener.Addr()
		if err := hostile.CheckTarget(a.public.String()); err != nil {
			t.Fatal(err)
		}
		dial := new(net.Dialer).DialContext
		if a.fakeTime {
			public := inMemory(t, a.app.public)
			inMemory(t, a.app.metrics)
			dial = func(ctx context.Context, _, _ string) (net.Conn, error) { return public.dial(ctx) }
		}
		a.connect = func(ctx context.Context) (net.Conn, error) { return dial(ctx, "tcp", a.public.String()) }
		a.client = &http.Client{Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if err := hostile.CheckTarget(address); err != nil {
					return nil, err
				}
				return dial(ctx, network, address)
			},
		}}
		done := make(chan error, 1)
		go func() { done <- a.app.serve(ctx) }()
		a.stop = sync.OnceFunc(func() {
			cancel()
			if err := waitFor(t, done); err != nil {
				t.Errorf("serve() = %v", err)
			}
		})
		defer a.stop()
		a.started = time.Now()
		test(t, a)
	}
	if realClock() {
		run(t)
		return
	}
	wait.LongBubble(t, limit, run)
}

// quickContent returns a copy of the game data in which a new nation can have archers and ships after minutes, so that there are
// units to hide and to give orders to. Otherwise that takes hours of workshops.
func quickContent(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(testConfig().ContentDir)); err != nil {
		t.Fatal(err)
	}
	for _, unit := range []struct{ file, key, cost, takes string }{
		{"ranged.yaml", "archers", "goods: [{good: lumber, amount: 2000}]", "recruit_time: 15"},
		{"transport.yaml", "merchant_ships", "goods: [{good: lumber, amount: 15000}, {good: fabric, amount: 3000}]", "recruit_time: 40"},
	} {
		path := filepath.Join(dir, "units", unit.file)
		text, err := os.ReadFile(path) //nolint:gosec // A file of this test.
		if err != nil {
			t.Fatal(err)
		}
		start := bytes.Index(text, []byte("- key: "+unit.key))
		if start < 0 || !bytes.Contains(text[start:], []byte(unit.cost)) || !bytes.Contains(text[start:], []byte(unit.takes)) {
			t.Fatalf("%s has other %s than this test knows", path, unit.key)
		}
		quick := bytes.Replace(text[start:], []byte(unit.cost), []byte("goods: [{good: grain, amount: 2000}]"), 1)
		quick = bytes.Replace(quick, []byte(unit.takes), []byte("recruit_time: 1"), 1)
		if err := os.WriteFile(path, append(text[:start:start], quick...), 0o600); err != nil { //nolint:gosec // As above.
			t.Fatal(err)
		}
	}
	return dir
}

// migrated returns the URL of a new database with all tables.
func migrated(t *testing.T) string {
	t.Helper()
	databaseURL := testdb.New(t)
	migrator, err := store.NewMigrator(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := migrator.Close(); err != nil {
		t.Fatal(err)
	}
	return databaseURL
}

// settle waits until nobody has anything to do any more before the next tick. With a real clock it only gives them time.
func (a *arena) settle() {
	if a.fakeTime {
		synctest.Wait()
		return
	}
	time.Sleep(500 * time.Millisecond)
}

func (a *arena) eventually(what string, happened func() bool) {
	a.t.Helper()
	wait.Until(a.t, arenaTime, what, happened)
}

// reach waits until a match has run a tick, for as long as that may take.
func (a *arena) reach(m *match.Running, tick kernel.Tick) {
	a.t.Helper()
	limit := arenaTime + time.Duration(max(0, tick-m.Tick()))*match.TickLength
	wait.Until(a.t, limit, fmt.Sprintf("tick %d", tick), func() bool { return m.Tick() >= tick },
		func() string { return fmt.Sprintf("the match is at tick %d, and its error is %v", m.Tick(), m.Err()) })
}

// together lets a function start two matches, and returns once both have run their first ticks. They are at the same tick then, and
// stay so whenever the arena has settled.
//
// The host looks for new matches once in a second. If it looked between the two starts, one match would stay a second ahead of the
// other for good. So this waits until the host has looked. It looks again only after time has passed, and none does while the
// function starts the matches.
func (a *arena) together(start func() (first, second store.Match)) (first, second store.Match) {
	a.t.Helper()
	a.settle()
	began := time.Now()
	first, second = start()
	if passed := time.Since(began); passed > 0 {
		a.t.Fatalf("%v passed between the starts of two matches, so they may not run in step", passed)
	}
	one, two := a.running(first.ID), a.running(second.ID)
	a.pause(match.TickLength)
	if one.Tick() == 0 || one.Tick() != two.Tick() {
		a.t.Fatalf("two matches that started together are at ticks %d and %d, with the errors %v and %v", one.Tick(), two.Tick(), one.Err(), two.Err())
	}
	return first, second
}

// comeBack waits as long as the server has told somebody to, who has been trying since then. If that takes too long the test has
// failed, and it returns false.
func (a *arena) comeBack(who string, since time.Time, wait time.Duration) bool {
	a.t.Helper()
	if tried := time.Since(since); tried+wait > arenaTime {
		a.t.Errorf("%s has tried for %v, and is told to wait for %v more", who, tried, wait)
		return false
	}
	time.Sleep(wait)
	return true
}

// player is an account with a session. Its token is the name.
type player struct {
	name string
	user store.UserID
}

func (p *player) session() []byte {
	hash := sha256.Sum256([]byte(p.name))
	return hash[:]
}

func (a *arena) player(name string) *player {
	a.t.Helper()
	user, err := a.data.SignIn(a.t.Context(), store.Identity{Issuer: a.issuer.URL, Subject: name}, "")
	if err != nil {
		a.t.Fatal(err)
	}
	p := &player{name, user.ID}
	// The database has the time of today, whatever the clock of the arena says.
	if err := a.data.CreateSession(a.t.Context(), user.ID, p.session(), "", time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		a.t.Fatal(err)
	}
	return p
}

// matchSeed makes all matches of an arena the same but for their nations and players.
const matchSeed = "the hostile client has this seed"

// start starts a match of these players and bots.
func (a *arena) start(players []*player, bots ...string) store.Match {
	a.t.Helper()
	return a.startAs(nil, players, bots...)
}

// startAs is start where the first players have picked these nations.
func (a *arena) startAs(nations []string, players []*player, bots ...string) store.Match {
	a.t.Helper()
	return a.startWith(func(_ *lobby.Lobby, m store.Match) {
		for i, nation := range nations {
			a.reserve(m, players[i], nation)
		}
	}, players, bots...)
}

// reserve gives a player a nation without asking what the player has paid for.
func (a *arena) reserve(m store.Match, p *player, nation string) {
	a.t.Helper()
	if err := a.data.ReserveNation(a.t.Context(), m.ID, p.user, nation, func(store.Match) error { return nil }); err != nil {
		a.t.Fatal(err)
	}
}

// startWith is start where something happens in the lobby once the players are there.
func (a *arena) startWith(before func(rooms *lobby.Lobby, m store.Match), players []*player, bots ...string) store.Match {
	a.t.Helper()
	ctx := a.t.Context()
	rooms := lobby.New(a.data, billing.NewEntitlements(a.data), lobbyConfig(a.set))
	m, err := rooms.Create(ctx, players[0].user, lobby.Settings{Name: "Arena", DurationDays: 7, Seats: len(players) + len(bots), Bots: bots})
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := a.app.db.Exec(ctx, "UPDATE matches SET seed = $2 WHERE id = $1", m.ID, []byte(matchSeed)); err != nil {
		a.t.Fatal(err)
	}
	for _, p := range players[1:] {
		if _, err := rooms.Join(ctx, p.user, string(m.ID), ""); err != nil {
			a.t.Fatal(err)
		}
	}
	before(rooms, m)
	if m, err = rooms.Start(ctx, players[0].user, string(m.ID)); err != nil {
		a.t.Fatal(err)
	}
	return m
}

func (a *arena) running(id store.MatchID) *match.Running {
	a.t.Helper()
	var running *match.Running
	a.eventually("the match to run", func() bool {
		var ok bool
		running, ok = a.app.matches.Match(id)
		return ok
	})
	return running
}

// glance keeps the first view that it gets.
type glance struct{ view *pb.ViewSnapshot }

func (g *glance) View(feed *vision.Feed, _ []match.Ran) {
	if g.view == nil {
		g.view = proto.CloneOf(feed.Next()).GetViewSnapshot()
	}
}

func (*glance) Over(*pb.GameOver, []match.Ran) {}

// view returns what a player may see now, without a socket, which would replace the one that is open.
func (a *arena) view(p *player, m store.Match) *pb.ViewSnapshot {
	a.t.Helper()
	seat, _ := m.SeatOf(p.user)
	g := &glance{}
	detach, err := a.running(m.ID).Attach(a.t.Context(), kernel.Seat(seat.No), g) //nolint:gosec // A seat of a match.
	if err != nil {
		a.t.Fatal(err)
	}
	detach()
	return g.view
}

func nationOf(m store.Match, p *player) string {
	seat, _ := m.SeatOf(p.user)
	return seat.Nation
}

// request sends a request with the session of a player and returns the status, the answer and Retry-After.
func (a *arena) request(p *player, method, path string) (status int, body string, wait time.Duration) {
	a.t.Helper()
	ctx, cancel := context.WithTimeout(a.t.Context(), arenaTime)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, "http://"+a.public.String()+path, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	r.Header.Set("Origin", testOrigin)
	if p != nil {
		r.AddCookie(&http.Cookie{Name: "session", Value: p.name}) //nolint:gosec // A request cookie has no flags.
	}
	res, err := a.client.Do(r)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return res.StatusCode, strings.TrimSpace(string(text)), retryAfter(res)
}

func retryAfter(res *http.Response) time.Duration {
	seconds, _ := strconv.Atoi(res.Header.Get("Retry-After"))
	return time.Duration(seconds) * time.Second
}

// ticket asks for a ticket until the limits give one.
func (a *arena) ticket(p *player, id store.MatchID) string {
	a.t.Helper()
	for start := time.Now(); ; {
		status, body, wait := a.request(p, http.MethodPost, "/api/matches/"+string(id)+"/ticket")
		switch {
		case status == http.StatusTooManyRequests && wait > 0 && a.comeBack(p.name, start, wait):
			continue
		case status != http.StatusCreated:
			a.t.Fatalf("%s gets no ticket: %d %s", p.name, status, body)
		}
		var answer struct{ Ticket string }
		if err := json.Unmarshal([]byte(body), &answer); err != nil {
			a.t.Fatal(err)
		}
		return answer.Ticket
	}
}

// refusal is why a handshake failed.
type refusal struct {
	status int
	body   string
	wait   time.Duration
}

func (r *refusal) Error() string { return fmt.Sprintf("%d %s", r.status, r.body) }

// dial opens a socket. An error of the server is a refusal.
func (a *arena) dial(id store.MatchID, ticket, origin string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(a.t.Context(), arenaTime)
	defer cancel()
	conn, res, err := websocket.Dial(ctx, "ws://"+a.public.String()+"/ws/matches/"+string(id), &websocket.DialOptions{ //nolint:bodyclose // Dial closes it.
		HTTPClient: a.client, HTTPHeader: http.Header{"Origin": {origin}}, Subprotocols: []string{"imperyalismo.v1", "ticket." + ticket},
	})
	if err != nil && res != nil {
		body, _ := io.ReadAll(res.Body)
		return nil, &refusal{res.StatusCode, strings.TrimSpace(string(body)), retryAfter(res)}
	}
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(-1)
	return conn, nil
}

// line is a socket whose messages are read as they come.
type line struct {
	conn   *websocket.Conn
	closed chan struct{} // Closed once nothing comes any more.

	mu    sync.Mutex
	other []*pb.ServerMessage // Everything but views, the oldest first.
	views []*pb.ServerMessage
	view  *pb.ViewSnapshot // The last whole one.
	end   error            // Why nothing comes any more. It is set before closed is closed.
}

var helloMessage = hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1}}})

// read collects what comes. If hear is not nil, it gets every message too.
func read(conn *websocket.Conn, hear func(*pb.ServerMessage)) *line {
	l := &line{conn: conn, closed: make(chan struct{})}
	go func() {
		defer close(l.closed)
		for {
			_, data, err := conn.Read(context.Background())
			m := &pb.ServerMessage{}
			if err == nil {
				err = proto.Unmarshal(data, m)
			}
			l.mu.Lock()
			switch {
			case err != nil:
				l.end = err
				l.mu.Unlock()
				return
			case m.GetViewSnapshot() != nil:
				l.view = m.GetViewSnapshot()
				l.views = append(l.views, m)
			case m.GetViewDelta() != nil:
				l.views = append(l.views, m)
			default:
				l.other = append(l.other, m)
			}
			l.mu.Unlock()
			if hear != nil {
				hear(m)
			}
		}
	}()
	return l
}

// open opens a socket for a player, waiting as long as the limits say, and says hello.
func (a *arena) open(p *player, id store.MatchID) *line {
	a.t.Helper()
	for start := time.Now(); ; {
		conn, err := a.dial(id, a.ticket(p, id), testOrigin)
		if refused, ok := errors.AsType[*refusal](err); ok && refused.wait > 0 && a.comeBack(p.name, start, refused.wait) {
			continue
		}
		if err != nil {
			a.t.Fatalf("%s gets no socket: %v", p.name, err)
		}
		l := read(conn, nil)
		l.say(helloMessage)
		a.eventually("the first view of "+p.name, func() bool { return l.snapshot() != nil || l.ended() })
		return l
	}
}

// say sends a message. That fails if the server has closed the socket, which is no fault.
func (l *line) say(data []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), arenaTime)
	defer cancel()
	_ = l.conn.Write(ctx, websocket.MessageBinary, data)
}

func (l *line) snapshot() *pb.ViewSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.view
}

// replies returns everything but views that has come so far.
func (l *line) replies() []*pb.ServerMessage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.other)
}

func (l *line) ended() bool {
	select {
	case <-l.closed:
		return true
	default:
		return false
	}
}

// code returns the close code of a socket that the server ends, or -1 if there was none.
func (l *line) code() websocket.StatusCode {
	select {
	case <-l.closed:
	case <-time.After(arenaTime):
		l.hangUp()
		l.end = fmt.Errorf("the server did not end the socket in %v: %w", arenaTime, l.end)
	}
	return websocket.CloseStatus(l.end)
}

func (l *line) hangUp() {
	_ = l.conn.CloseNow()
	// Ends without a limit: without the connection the reading ends, whatever the server does.
	<-l.closed
}

// witness is an honest player who plays while the server is under attack, and notes every time that it was not served:
//
//   - every tick brings a view, in order and without a gap, on one and the same socket. If the clock is real, several ticks may
//     come in one view, as the design allows for a busy server, but no more than match.MaxCatchUp;
//   - every ping is answered before the next one, a second later (or 30, on a real clock);
//   - every command is accepted and runs within 3 ticks (or in 30 seconds, on a real clock).
type witness struct {
	name  string
	line  *line
	match *match.Running
	stop  chan struct{}
	work  sync.WaitGroup

	mu           sync.Mutex
	views, pongs int
	results      int
	first, last  uint32
	pinged       uint32
	// waiting holds the number of the command that has no result yet, or 0, and ordered the tick at which it was sent.
	waiting, ordered uint32
	problems         []string
}

// commandOf returns the ID of the n-th command of a witness.
func (w *witness) commandOf(n uint32) string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", n) }

func (w *witness) complain(format string, args ...any) {
	w.problems = append(w.problems, fmt.Sprintf(format, args...))
}

func (a *arena) watch(p *player, m store.Match) *witness {
	a.t.Helper()
	running := a.running(m.ID)
	conn, err := a.dial(m.ID, a.ticket(p, m.ID), testOrigin)
	if err != nil {
		a.t.Fatal(err)
	}
	w := &witness{name: p.name, match: running, stop: make(chan struct{})}
	delay, skipped := uint32(3), uint32(1)
	patience := time.Second
	if !a.fakeTime {
		delay, skipped, patience = 150, match.MaxCatchUp, 30*time.Second
	}
	w.line = read(conn, func(message *pb.ServerMessage) { w.hear(message, delay, skipped) })
	w.line.say(helloMessage)
	a.eventually("the first view of "+p.name, func() bool { return w.line.snapshot() != nil })
	w.work.Go(func() {
		// Ends without a limit: finish closes stop.
		for n := uint32(1); ; n++ {
			w.mu.Lock()
			w.pinged = n
			train := w.waiting == 0 && n%5 == 1
			if train {
				w.waiting, w.ordered = n, uint32(running.Tick()) //nolint:gosec // Small.
			}
			w.mu.Unlock()
			w.line.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Ping{Ping: &pb.Ping{Nonce: n}}}))
			if train {
				w.line.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
					ClientCommandId: w.commandOf(n),
					Intention:       &pb.Command_SetReserve{SetReserve: &pb.SetReserve{Good: "grain", Amount: int64(n) * 1000}},
				}}}))
			}
			// Ends without a limit: an answer that is late is a complaint, and ends it too.
			for deadline := time.Now().Add(patience); ; {
				select {
				case <-w.stop:
					return
				case <-time.After(time.Second):
				}
				w.mu.Lock()
				answered := w.pongs == int(n)
				if late := time.Now().After(deadline) || a.fakeTime; !answered && late {
					w.complain("ping %d got no answer", n)
					w.pongs = int(n)
					answered = true
				}
				w.mu.Unlock()
				if answered {
					break
				}
			}
		}
	})
	return w
}

func (w *witness) hear(m *pb.ServerMessage, delay, skipped uint32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	view := func(tick uint32) {
		if w.views > 0 && (tick <= w.last || tick > w.last+skipped) {
			w.complain("the view of tick %d came after that of tick %d", tick, w.last)
		}
		if w.views == 0 {
			w.first = tick
		}
		w.last = tick
		w.views++
	}
	switch {
	case m.GetViewSnapshot() != nil:
		if w.views > 0 {
			w.complain("the views began anew at tick %d", m.GetViewSnapshot().GetTick())
		}
		view(m.GetViewSnapshot().GetTick())
	case m.GetViewDelta() != nil:
		view(m.GetViewDelta().GetTick())
	case m.GetPong() != nil:
		if m.GetPong().GetNonce() == w.pinged {
			w.pongs++
		}
	case m.GetCommandResult() != nil:
		r := m.GetCommandResult()
		if !strings.HasPrefix(r.GetClientCommandId(), w.commandOf(0)[:24]) {
			return // An attack made this player send it.
		}
		if r.GetClientCommandId() != w.commandOf(w.waiting) || r.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED ||
			r.GetTick() > w.ordered+delay {
			w.complain("command %d, sent at tick %d, got %v", w.waiting, w.ordered, r)
		}
		w.waiting = 0
		w.results++
	}
}

// finish stops the witness and reports how it was served.
func (w *witness) finish(t *testing.T) {
	t.Helper()
	close(w.stop)
	wait.Done(t, 2*arenaTime, w.name+" to stop playing", w.work.Wait) // Twice, because a message has a limit itself.
	if w.line.ended() {
		t.Errorf("%s was cut off: %v", w.name, w.line.end)
	}
	w.line.hangUp()
	t.Logf("%s got %d views from tick %d to %d, %d pongs and %d results", w.name, w.views, w.first, w.last, w.pongs, w.results)
	if len(w.problems) > 0 {
		t.Errorf("%s was not served %d times, first: %s", w.name, len(w.problems), strings.Join(w.problems[:min(5, len(w.problems))], "; "))
	}
	if w.views < 2 || w.pongs == 0 || w.results == 0 {
		t.Errorf("%s was hardly served at all", w.name)
	}
}

// slack is how many more goroutines there may be after an attack than before it: those of a query, of a connection of the
// database pool or of a bot that thinks. A single socket has nine.
const slack = 6

var ledgerFault = regexp.MustCompile(`(?m)^match_ledger_mismatches_total (.*)$`)

// check does what must hold after every attack: the server is there with nothing left of it, the honest players were served,
// the ledgers add up, and both matches are what their logs say.
func (a *arena) check(goroutinesBefore int) {
	t := a.t
	t.Helper()
	a.eventually("the goroutines of the attack to end", func() bool {
		a.settle()
		return runtime.NumGoroutine() <= goroutinesBefore+slack
	})
	// The ledger is audited in the ticks of the economy, so wait for the next one.
	matches := []store.Match{a.attacked, a.other}
	audit := (max(a.running(a.attacked.ID).Tick(), a.running(a.other.ID).Tick())/kernel.Tick(kernel.Economy) + 1) * kernel.Tick(kernel.Economy)
	for _, m := range matches {
		running := a.running(m.ID)
		a.eventually("the next audit", func() bool {
			select {
			case <-running.Done():
				t.Fatalf("match %s has stopped: %v\n%s", m.ID, running.Err(), a.trouble())
			default:
			}
			return running.Tick() > audit
		})
	}
	if used := a.app.db.Stat().AcquiredConns(); a.fakeTime && used > slack {
		t.Errorf("%d connections of the database are still in use", used)
	}
	if fault := ledgerFault.FindStringSubmatch(a.metrics()); fault == nil || fault[1] != "0" {
		t.Errorf("mismatches of the ledger: %v", fault)
	}
	for _, w := range a.honest {
		w.finish(t)
	}
	elapsed := time.Since(a.started)
	a.stop()
	if trouble := a.trouble(); trouble != "" {
		t.Errorf("the log tells of errors:\n%s", trouble)
	}

	db, err := store.OpenPool(t.Context(), a.app.db.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data := store.New(db)
	for _, m := range matches {
		now, err := data.Match(t.Context(), m.ID)
		if err != nil || now.Status != store.StatusRunning {
			t.Errorf("match %s is %q, %v", m.ID, now.Status, err)
		}
		verdict, err := match.Verify(t.Context(), data, ruleset.New(a.set), m.ID, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		// The first and the last hash are those of snapshots, and there is one more for each minute.
		if verdict.Difference != nil || verdict.Hashes < 2 || verdict.Uncovered > 0 || !verdict.Rebuilt {
			t.Errorf("the replay of match %s: %+v, difference %+v", m.ID, verdict, verdict.Difference)
		}
	}
	commands, err := data.CommandsAfter(t.Context(), a.attacked.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	taken := 0
	seat, _ := a.attacked.SeatOf(a.mallory.user)
	for _, c := range commands {
		if c.Seat == seat.No {
			taken++
		}
	}
	t.Logf("%d commands of mallory reached the match in %v", taken, elapsed.Round(time.Second))
	if most := 100 + int(elapsed/(50*time.Millisecond)) + 1; taken > most { // The design allows 100 at once and 20 a second.
		t.Errorf("%d commands of mallory reached the match in %v, want at most %d", taken, elapsed, most)
	}
}

// metrics returns what the server measures. The endpoint is private, so an attacker cannot do this.
func (a *arena) metrics() string {
	r := httptest.NewRequestWithContext(a.t.Context(), http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	a.app.metrics.server.Handler.ServeHTTP(w, r)
	return w.Body.String()
}

// trouble returns the lines of the log that an attack must not cause: all errors, and anything about a panic. With a real
// clock a match may fall behind on a busy computer, which is only a warning.
func (a *arena) trouble() string {
	var lines []string
	for text := range strings.Lines(a.logs.String()) {
		var entry struct{ Level, Msg string }
		if err := json.Unmarshal([]byte(text), &entry); err != nil {
			lines = append(lines, "not a line of the log: "+text)
			continue
		}
		behind := entry.Msg == "match fell behind"
		if entry.Level == "ERROR" || entry.Level == "WARN" && (a.fakeTime || !behind) || strings.Contains(text, "panic") {
			lines = append(lines, text)
		}
	}
	text := strings.Join(lines, "")
	return text[:min(len(text), 5000)]
}
