package gateway

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	// ticketTime is how long a ticket can be used.
	ticketTime = 30 * time.Second
	// subprotocol is the WebSocket subprotocol that a client offers and the server chooses.
	subprotocol = "imperyalismo.v1"
	// ticketPrefix starts the second subprotocol that a client offers. The rest of it is the ticket.
	ticketPrefix = "ticket."
	// storeTimeout is the longest that a question to the database may take.
	storeTimeout = 5 * time.Second
)

// Store is where tickets, sessions, the chat, the visits and the requests of agents are kept. [store.Store] implements it.
type Store interface {
	IssueTicket(ctx context.Context, ticketHash, session []byte, match store.MatchID, lasts time.Duration) error
	RedeemTicket(ctx context.Context, ticketHash []byte) (store.SocketTicket, error)
	SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (store.User, error)
	SaveChat(ctx context.Context, match store.MatchID, user store.UserID, recipient int, body string) (store.ChatMessage, store.UserID, error)
	Chat(ctx context.Context, match store.MatchID, user store.UserID, most int) (store.Chat, error)
	MuteChat(ctx context.Context, match store.MatchID, user store.UserID, seat int, muted bool) error
	// LastVisit returns when the player was connected last, and since when the seat is theirs.
	LastVisit(ctx context.Context, match store.MatchID, user store.UserID) (store.Visit, error)
	SaveVisit(ctx context.Context, match store.MatchID, user store.UserID, tick int64) error
	// CommandWithID returns the command for which a seat has used an ID, or store.ErrNotFound.
	CommandWithID(ctx context.Context, match store.MatchID, seat int, id store.CommandID) (store.Command, error)
	// SaveAgentChat is SaveChat for what an agent of the player writes.
	SaveAgentChat(
		ctx context.Context, match store.MatchID, user store.UserID, from store.AgentMessage, recipient int, body string,
	) (store.ChatMessage, store.UserID, error)
	Requests
}

// Requests are the commands of agents that wait for the player, see ceding.go.
type Requests interface {
	AgentRequest(ctx context.Context, match store.MatchID, user store.UserID, id store.CommandID) (store.AgentRequest, error)
	AskPlayer(ctx context.Context, n store.NewAgentRequest) (store.AgentRequest, error)
	PlayerRequest(ctx context.Context, user store.UserID, id string) (store.AgentRequest, error)
	AnswerRequest(ctx context.Context, user store.UserID, id string, confirm bool) (store.AgentRequest, error)
	FinishRequest(ctx context.Context, id string, result int, tick int64) error
}

// Match is a match that runs on this server, such as [match.Running].
type Match interface {
	Attach(ctx context.Context, seat kernel.Seat, v match.Viewer) (detach func(), err error)
	Submit(ctx context.Context, seat kernel.Seat, source store.Source, id kernel.CommandID, payload []byte) (kernel.Receipt, error)
	Order(ctx context.Context, seat kernel.Seat, right store.AgentRight, id kernel.CommandID, payload []byte) (match.Ran, error)
	Confirm(ctx context.Context, seat kernel.Seat, id kernel.CommandID, payload []byte) (match.Ran, error)
	Cedes(ctx context.Context, seat kernel.Seat, payload []byte) (gives, unsure bool, err error)
	Look(ctx context.Context, seat kernel.Seat) (*pb.ViewSnapshot, error)
	Preview(ctx context.Context, seat kernel.Seat, request *pb.PreviewOrders) (*pb.OrdersPreview, error)
	Try(ctx context.Context, seat kernel.Seat, payload []byte) (kernel.Result, error)
	AwayReport(ctx context.Context, seat kernel.Seat, visitor store.UserID, visit store.Visit) (*pb.AwayReport, error)
	Seats() []store.Seat
	Tick() kernel.Tick
	Done() <-chan struct{}
}

// Gate lets only signed-in players through.
type Gate interface {
	RequireSession(next auth.SessionHandler) http.HandlerFunc
}

// Lobby knows which matches a player may know about. It returns store.ErrNotFound for all others.
type Lobby interface {
	Match(ctx context.Context, user store.UserID, id string) (store.Match, error)
}

// Config describes a Gateway. Only Limits, Logger and Signals are optional.
type Config struct {
	// PublicURL is the origin of the pages that may open a socket.
	PublicURL string
	Store     Store
	Gate      Gate
	Lobby     Lobby
	// Running returns a match that runs on this server, and whether there is one.
	Running func(store.MatchID) (Match, bool)
	// Limits are the buckets of the seats and players, to share with another way into the matches.
	Limits *Limits
	Logger *slog.Logger
	// Signals may be nil.
	Signals Signals
}

// Signals looks for signs of cheating in what players send. Its methods must be quick and never wait for anything, because
// some are called in the goroutine of a match. What becomes of it is never told to a client.
type Signals interface {
	// Malformed is called once for each socket that closed over malformed input.
	Malformed(match store.MatchID, user store.UserID, tick kernel.Tick)
	// InvalidTarget is called for each command from a browser or an agent, also one that the agent only tries, whose target
	// was missing, hidden or not under the player's control.
	InvalidTarget(match store.MatchID, user store.UserID, tick kernel.Tick)
}

// noSignals looks for nothing.
type noSignals struct{}

func (noSignals) Malformed(store.MatchID, store.UserID, kernel.Tick)     {}
func (noSignals) InvalidTarget(store.MatchID, store.UserID, kernel.Tick) {}

// Gateway gives out tickets and serves game sockets. The protocol is described in
// docs/design/architecture.md.
type Gateway struct {
	config Config

	mu sync.Mutex
	// ctx is nil before Run. All sockets end with it.
	ctx context.Context //nolint:containedctx // Sockets outlive the requests that open them.
	// closed means that no socket may be added to open, because Run waits for it.
	closed bool
	open   sync.WaitGroup
	// newest holds the socket of each seat that has one.
	newest map[seatKey]*socket
	// rooms holds the chat of each match that has a socket, or in which an agent is writing.
	rooms map[store.MatchID]*room
	// previews holds the seats for which a preview of the standing orders is worked out, or an order tried.
	previews map[seatKey]bool
}

type seatKey struct {
	match store.MatchID
	seat  kernel.Seat
}

// New returns a Gateway. It refuses sockets until Run is called.
func New(config Config) *Gateway {
	config.Logger = cmp.Or(config.Logger, slog.New(slog.DiscardHandler))
	config.Limits = cmp.Or(config.Limits, NewLimits(nil))
	if config.Signals == nil {
		config.Signals = noSignals{}
	}
	return &Gateway{
		config: config, newest: map[seatKey]*socket{}, rooms: map[store.MatchID]*room{}, previews: map[seatKey]bool{},
	}
}

// Run accepts sockets until ctx ends, then closes all and returns once they are gone. That takes little
// more than closeTimeout. Matches should end with the same ctx, so that a client can tell a server that
// restarts from a match that ends.
func (g *Gateway) Run(ctx context.Context) {
	g.mu.Lock()
	g.ctx = ctx
	g.mu.Unlock()
	<-ctx.Done()
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.open.Wait()
}

// Register implements httpapi.Routes.
func (g *Gateway) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/matches/{id}/ticket", g.config.Gate.RequireSession(g.issue))
	mux.HandleFunc("GET /ws/matches/{id}", g.accept)
}

// issue answers with a ticket. It needs no body and ignores one. Any server can do this, whichever runs the
// match. A match in which the player controls no seat gives the same answer as one that does not exist.
//
// A page cannot read why a handshake was refused, so this also tells it when its seat may open the next one.
func (g *Gateway) issue(w http.ResponseWriter, r *http.Request, user store.User, session []byte) {
	if wait := g.config.Limits.ticket(user.ID); wait > 0 {
		refuseFor(w, wait)
		return
	}
	m, err := g.config.Lobby.Match(r.Context(), user.ID, r.PathValue("id"))
	var seat kernel.Seat
	if err == nil {
		var ok bool
		if seat, ok = seatOf(m.Seats, user.ID); !ok {
			err = store.ErrNotFound
		}
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		refuse(w, http.StatusNotFound, "not_found")
		return
	case err == nil && eliminated(m.Seats, int(seat)): // For good, so the client must not ask again.
		refuse(w, http.StatusConflict, "eliminated")
		return
	case err == nil && m.Status == store.StatusFinished:
		refuse(w, http.StatusConflict, "match_over")
		return
	case err == nil && m.Status == store.StatusPaused: // Why is not for players.
		refuse(w, http.StatusConflict, "match_paused")
		return
	case err == nil && m.Suspended: // Every seat gets the same.
		refuse(w, http.StatusConflict, "match_suspended")
		return
	case err == nil && m.Status != store.StatusRunning:
		refuse(w, http.StatusConflict, "match_not_running")
		return
	case err == nil:
		if wait := g.config.Limits.openWait(seatKey{m.ID, seat}); wait > 0 {
			refuseFor(w, wait)
			return
		}
	}
	ticket := rand.Text()
	if err == nil {
		err = g.config.Store.IssueTicket(r.Context(), hash(ticket), session, m.ID, ticketTime)
	}
	if err != nil {
		telemetry.LogFailure(r.Context(), g.config.Logger, "ticket not issued", err)
		refuse(w, http.StatusInternalServerError, "internal")
		return
	}
	answer(w, http.StatusCreated, map[string]string{"ticket": ticket})
}

// accept opens a socket. Everything that can be refused before the upgrade is, so a stranger never gets
// a socket. A browser hides the reason from the page, which learns it when it asks for the next ticket.
func (g *Gateway) accept(w http.ResponseWriter, r *http.Request) {
	// Browsers always send Origin with a WebSocket, and a page cannot forge it. The library would also
	// accept any origin that equals the Host header, which is not enough.
	if sent := r.Header.Values("Origin"); len(sent) != 1 || sent[0] != g.config.PublicURL {
		refuse(w, http.StatusForbidden, "foreign_origin")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storeTimeout)
	defer cancel()
	ticket, err := g.config.Store.RedeemTicket(ctx, hash(offeredTicket(r)))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		telemetry.LogFailure(r.Context(), g.config.Logger, "ticket not redeemed", err)
		refuse(w, http.StatusInternalServerError, "internal")
		return
	}
	if err != nil || string(ticket.Match) != r.PathValue("id") {
		refuse(w, http.StatusUnauthorized, "invalid_ticket")
		return
	}
	running, ok := g.config.Running(ticket.Match)
	if !ok {
		refuse(w, http.StatusServiceUnavailable, "match_not_here")
		return
	}
	seat, ok := seatOf(running.Seats(), ticket.User)
	if !ok {
		refuse(w, http.StatusUnauthorized, "invalid_ticket")
		return
	}
	// Only after the ticket and the seat, so that a stranger learns nothing. Opening is what costs, because
	// every socket gets a view of its own.
	if wait := g.config.Limits.open(seatKey{ticket.Match, seat}); wait > 0 {
		refuseFor(w, wait)
		return
	}
	base, ok := g.enter()
	if !ok {
		refuse(w, http.StatusServiceUnavailable, "shutting_down")
		return
	}
	var s *socket
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{subprotocol}, InsecureSkipVerify: true, // The origin was checked above.
		// Only a read calls this, and run starts the reading.
		OnPingReceived: func(context.Context, []byte) bool { return s.pinged() },
	})
	if err != nil { // Accept has answered.
		g.open.Done()
		return
	}
	s = newSocket(base, g, conn, running, ticket, seat)
	// The request ends here, so that its line in the access log and its duration are about the handshake.
	go func() {
		defer g.open.Done()
		s.run()
	}()
}

// enter counts a new socket, unless the server is stopping or has not started.
func (g *Gateway) enter() (base context.Context, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctx == nil || g.closed {
		return nil, false
	}
	g.open.Add(1)
	return g.ctx, true
}

// replace makes a socket the only one of its seat. An older one closes, also that of a player who has just lost the seat.
func (g *Gateway) replace(s *socket) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if older := g.newest[s.key()]; older != nil {
		if older.ticket.User == s.ticket.User {
			older.end(errReplaced)
		} else {
			older.end(errSeatLost)
		}
	}
	g.newest[s.key()] = s
	s.room = g.enterRoom(s.ticket.Match)
}

// forget removes a socket that has closed, unless a newer one took its place.
func (g *Gateway) forget(s *socket) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.newest[s.key()] == s {
		delete(g.newest, s.key())
	}
	if s.room != nil {
		g.leaveRoom(s.ticket.Match, s.room)
	}
}

// seatOf returns the seat that a player controls, and whether there is one. A seat that a bot has taken
// over does not count.
func seatOf(seats []store.Seat, user store.UserID) (kernel.Seat, bool) {
	for _, s := range seats {
		if user != "" && s.User == user && s.Controller == store.ControllerHuman {
			return kernel.Seat(s.No), true //nolint:gosec // The database allows 1 to 16.
		}
	}
	return 0, false
}

// offeredTicket returns the ticket in a handshake, or nothing. It is one of the subprotocols, because that
// is the only header a page can set for a WebSocket. Unlike an address, headers are not in access logs.
func offeredTicket(r *http.Request) string {
	for _, line := range r.Header.Values("Sec-WebSocket-Protocol") {
		for offer := range strings.SplitSeq(line, ",") {
			if ticket, ok := strings.CutPrefix(strings.TrimSpace(offer), ticketPrefix); ok {
				return ticket
			}
		}
	}
	return ""
}

func hash(ticket string) []byte {
	sum := sha256.Sum256([]byte(ticket))
	return sum[:]
}

func refuse(w http.ResponseWriter, status int, code string) {
	answer(w, status, map[string]string{"error": code})
}

// refuseFor answers that a limit is reached, and in how many whole seconds to try again.
func refuseFor(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.FormatInt(int64((wait+time.Second-1)/time.Second), 10))
	refuse(w, http.StatusTooManyRequests, "rate_limited")
}

func answer(w http.ResponseWriter, status int, value map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
