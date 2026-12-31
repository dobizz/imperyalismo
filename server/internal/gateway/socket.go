package gateway

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// protocolVersion is the only version of the protocol that this server speaks.
	protocolVersion = 1
	// maxMessage is the size of the largest message from a client, in bytes.
	maxMessage = kernel.MaxPayload
	// helloTimeout is how long a client may take to say Hello.
	helloTimeout = 5 * time.Second
	// readTimeout is how long the rest of a message may take once it has begun.
	readTimeout = 5 * time.Second
	// pingEvery is the time between two pings of the WebSocket protocol, which a browser answers by
	// itself, and pongTimeout how long the answer may take.
	pingEvery   = 15 * time.Second
	pongTimeout = 10 * time.Second
	// writeTimeout is the longest that one message may take to leave.
	writeTimeout = 15 * time.Second
	// closeTimeout is how long the other side may take to agree to the end.
	closeTimeout = 2 * time.Second
	// sessionEvery is the time between two looks at the session and the account.
	sessionEvery = 5 * time.Second
	// maxUnanswered is how many commands of one socket can wait for their result.
	maxUnanswered = 32
)

// closing is why the server closes a socket. The client gets the code and the text.
type closing struct {
	code websocket.StatusCode
	text string
}

func (c closing) Error() string { return c.text }

// The reasons to close a socket. What a client should do is in docs/design/architecture.md.
var (
	errGoingAway    = closing{websocket.StatusGoingAway, "server stops"}
	errTooBig       = closing{websocket.StatusMessageTooBig, "message too big"}
	errInternal     = closing{websocket.StatusInternalError, "internal error"}
	errMalformed    = closing{4000, "malformed message"}
	errVersion      = closing{4001, "unsupported protocol version"}
	errNoHello      = closing{4002, "no hello in time"}
	errSessionEnded = closing{4003, "session ended"}
	errSeatLost     = closing{4004, "seat lost"}
	errReplaced     = closing{4005, "replaced by a newer socket"}
	errTooSlow      = closing{4006, "too slow"}
	errMatchStopped = closing{4007, "match stopped"}
	errNoAnswer     = closing{4008, "no answer to a ping"}
	errFlooding     = closing{4009, "too many messages"}
	errGameOver     = closing{4010, "game over"}
	// errGone means that the connection has ended already, so nobody gets the code.
	errGone = closing{websocket.StatusNormalClosure, "closed by the client"}
)

// socket is one connection of a player to a match.
//
// Goroutines: run waits for the end and cleans up. read handles what the client sends, submit gives its
// commands to the match one after the other, chat saves what the player says, visit reports
// what happened before and keeps the time, write sends, and two more look
// after the session and the connection. A preview of the standing orders has one of its own while it lasts. View runs in the goroutine of the match. None of them waits for a slow
// client but write.
type socket struct {
	gateway *Gateway
	conn    *websocket.Conn
	match   Match
	ticket  store.SocketTicket
	seat    kernel.Seat
	started time.Time

	// ctx ends when the socket begins to close, with the reason as its cause.
	ctx context.Context //nolint:containedctx // It is the life of the socket.
	end context.CancelCauseFunc
	// wire ends the connection itself without a goodbye. Reads and writes use this one, because the
	// library drops the connection when their context ends, and then no close code would arrive.
	wire context.Context //nolint:containedctx // As above.
	cut  context.CancelFunc
	work sync.WaitGroup

	out      outbox
	commands chan command // Has room for all that are unanswered.
	mu       sync.Mutex
	// unanswered holds the commands of this socket without a result.
	unanswered map[kernel.CommandID]bool

	// over is set once GameOver is on its way. Then the end of the match is no reason to close before that has left.
	over atomic.Bool

	struck sync.Once

	room *room // Set before anything uses it, when the socket joins.
	talk chan talk
}

type command struct {
	id      kernel.CommandID
	payload []byte
}

func newSocket(base context.Context, g *Gateway, conn *websocket.Conn, m Match, ticket store.SocketTicket, seat kernel.Seat) *socket {
	s := &socket{
		gateway: g, conn: conn, match: m, ticket: ticket, seat: seat, started: time.Now(),
		out: newOutbox(), commands: make(chan command, maxUnanswered), unanswered: map[kernel.CommandID]bool{},
		talk: make(chan talk, maxTalk),
	}
	s.ctx, s.end = context.WithCancelCause(base)
	s.wire, s.cut = context.WithCancel(context.WithoutCancel(base))
	// The limit is in next. That of the library closes the connection itself, before it says why. Then a view that is just
	// being written fails first, and the socket seems to end because the client is gone.
	conn.SetReadLimit(-1)
	return s
}

func (s *socket) key() seatKey { return seatKey{s.ticket.Match, s.seat} }

// run serves the socket and returns when nothing of it is left.
func (s *socket) run() {
	s.start(func() error {
		err := s.read()
		if errors.Is(err, errMalformed) || errors.Is(err, errTooBig) {
			s.strike()
			// Not for a message that took too long, which a bad network does too.
			s.gateway.config.Signals.Malformed(s.ticket.Match, s.ticket.User, s.match.Tick())
		}
		return err
	})
	select {
	case <-s.ctx.Done():
	case <-s.match.Done():
		if s.over.Load() {
			select {
			case <-s.ctx.Done():
			case <-time.After(writeTimeout):
			}
		}
		s.end(errMatchStopped)
	}
	reason := s.reason()
	hurry := time.AfterFunc(closeTimeout, s.cut)
	_ = s.conn.Close(reason.code, reason.text) // Fails if the client is gone.
	hurry.Stop()
	s.cut()
	s.work.Wait()
	s.gateway.forget(s)
	s.gateway.config.Logger.Info("socket closed", "match", string(s.ticket.Match), "code", int(reason.code),
		"reason", reason.text, "seconds", int(time.Since(s.started).Seconds()))
}

// strike counts the socket as one that the client misused, once. It is called where that is noticed and before the socket ends,
// so that it holds before the client learns of it and comes back, and also if the socket ends for another reason meanwhile.
func (s *socket) strike() {
	s.struck.Do(func() { s.gateway.config.Limits.malformed(s.key()) })
}

// reason returns why the socket closes. A match that ends because the server stops counts as the latter.
func (s *socket) reason() closing {
	cause := context.Cause(s.ctx)
	reason, ok := errors.AsType[closing](cause)
	switch {
	case (!ok || reason == errMatchStopped) && s.gateway.stopping():
		return errGoingAway
	case !ok:
		s.gateway.config.Logger.Error("socket failed", "match", string(s.ticket.Match), "error", cause)
		return errInternal
	}
	return reason
}

func (g *Gateway) stopping() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ctx.Err() != nil
}

// start runs a part of the socket in a goroutine. An error ends the socket. So does a panic, which would
// otherwise end the server with every match on it.
func (s *socket) start(part func() error) {
	s.work.Go(func() {
		defer func() {
			if reason := recover(); reason != nil {
				s.end(fmt.Errorf("panic: %v\n%s", reason, debug.Stack()))
			}
		}()
		if err := part(); err != nil && (!errors.Is(err, errMatchStopped) || !s.over.Load()) {
			s.end(err)
		}
	})
}

// read handles the messages of the client in order. Nothing in it may wait for long, because the library
// answers pings and notices the end of the connection only during a read.
func (s *socket) read() error {
	late := time.AfterFunc(helloTimeout, func() { s.end(errNoHello) })
	defer late.Stop()
	kind, data, err := s.next()
	if err != nil {
		return err
	}
	first, err := parse(kind, data)
	if err != nil {
		return err
	}
	hello := first.GetHello()
	if hello == nil {
		return errMalformed
	}
	if hello.GetProtocolVersion() != protocolVersion {
		_ = s.send(&pb.ServerMessage{Message: &pb.ServerMessage_Notice{
			Notice: &pb.Notice{Code: pb.NoticeCode_NOTICE_CODE_UNSUPPORTED_PROTOCOL_VERSION},
		}})
		return errVersion
	}
	if !late.Stop() {
		return errNoHello
	}
	detach, err := s.join()
	if err != nil {
		return err
	}
	defer detach()
	for {
		if err := s.handle(); err != nil {
			return err
		}
	}
}

// handle takes one message after Hello. Each costs the seat a token before anything else is done with it.
func (s *socket) handle() error {
	kind, data, err := s.next()
	if err != nil {
		return err
	}
	verdict := s.gateway.config.Limits.Message(s.ticket.Match, s.seat)
	if verdict == Flooding {
		return errFlooding
	}
	message, err := parse(kind, data)
	switch {
	case err != nil:
		return err
	case verdict == Limited:
		return s.drop(message)
	}
	return s.receive(message)
}

// next returns the next message of the client, not yet parsed.
func (s *socket) next() (websocket.MessageType, []byte, error) {
	kind, reader, err := s.conn.Reader(s.wire)
	var data []byte
	if err == nil {
		late := time.AfterFunc(readTimeout, func() {
			s.strike()
			s.end(errMalformed)
		})
		data, err = io.ReadAll(io.LimitReader(reader, maxMessage+1))
		late.Stop()
	}
	if len(data) > maxMessage {
		return 0, nil, errTooBig
	}
	if err != nil {
		return 0, nil, errGone // The library has sent a code if the client broke the WebSocket protocol.
	}
	return kind, data, nil
}

func parse(kind websocket.MessageType, data []byte) (*pb.ClientMessage, error) {
	message := &pb.ClientMessage{}
	// What this version does not know must not get into the command log, where a later one could read it.
	if kind != websocket.MessageBinary || (proto.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data, message) != nil {
		return nil, errMalformed
	}
	return message, nil
}

// drop handles a message for which the seat had no token. Only a command, chat and a preview are answered, so that the
// client knows to send them again. What is malformed stays so.
func (s *socket) drop(message *pb.ClientMessage) error {
	switch m := message.GetMessage().(type) {
	case *pb.ClientMessage_Command:
		id, ok := parseID(m.Command.GetClientCommandId())
		if !ok {
			return errMalformed
		}
		s.mu.Lock()
		waits := s.unanswered[id]
		s.mu.Unlock()
		// A command that waits was taken before, and its result is still to come.
		if !waits && !s.out.reply(result(id, kernel.RateLimited, 0)) {
			return errTooSlow
		}
		return nil
	case *pb.ClientMessage_SetViewport:
		if !validViewport(m.SetViewport) {
			return errMalformed
		}
		return nil
	case *pb.ClientMessage_Ping:
		return nil
	case *pb.ClientMessage_SendChat:
		return s.refuseChat(m.SendChat.GetNonce())
	case *pb.ClientMessage_MuteNation:
		return s.refuseChat(m.MuteNation.GetNonce())
	case *pb.ClientMessage_PreviewOrders:
		return s.refusePreview(m.PreviewOrders.GetNonce())
	}
	return errMalformed
}

// pinged takes a token for a ping of the WebSocket protocol, and reports whether to answer it. Browsers
// send none, but every one costs an answer.
func (s *socket) pinged() bool {
	verdict := s.gateway.config.Limits.Message(s.ticket.Match, s.seat)
	if verdict == Flooding {
		s.end(errFlooding)
	}
	return verdict == Allowed
}

// join takes the seat, welcomes the client and begins to send views.
func (s *socket) join() (detach func(), err error) {
	s.gateway.replace(s)
	s.out.reply(&pb.ServerMessage{Message: &pb.ServerMessage_Welcome{
		Welcome: &pb.Welcome{ProtocolVersion: protocolVersion, Tick: uint32(s.match.Tick())}, //nolint:gosec // 32 bits last 27 years.
	}})
	detach, err = s.match.Attach(s.ctx, s.seat, s)
	switch {
	case errors.Is(err, match.ErrGameOver): // All that is left is to say so.
		s.start(s.write)
		return func() {}, nil
	case errors.Is(err, match.ErrStopped):
		return nil, errMatchStopped
	case s.ctx.Err() != nil && err != nil:
		return nil, context.Cause(s.ctx)
	case err != nil:
		return nil, err
	}
	s.start(s.write)
	s.start(s.submit)
	s.start(s.chat)
	s.start(s.visit)
	s.start(s.watchSession)
	s.start(s.watchConnection)
	return detach, nil
}

func (s *socket) receive(message *pb.ClientMessage) error {
	switch m := message.GetMessage().(type) {
	case *pb.ClientMessage_Command:
		return s.order(m.Command)
	case *pb.ClientMessage_SetViewport:
		// Everything is sent whatever the viewport is, which is allowed: it can only ever reduce that.
		if !validViewport(m.SetViewport) {
			return errMalformed
		}
		return nil
	case *pb.ClientMessage_Ping:
		if !s.out.reply(&pb.ServerMessage{Message: &pb.ServerMessage_Pong{
			Pong: &pb.Pong{Nonce: m.Ping.GetNonce(), Tick: uint32(s.match.Tick())}, //nolint:gosec // As in join.
		}}) {
			return errTooSlow
		}
		return nil
	case *pb.ClientMessage_SendChat:
		return s.hear(talk{nonce: m.SendChat.GetNonce(), say: m.SendChat})
	case *pb.ClientMessage_MuteNation:
		return s.hear(talk{nonce: m.MuteNation.GetNonce(), mute: m.MuteNation})
	case *pb.ClientMessage_PreviewOrders:
		return s.preview(m.PreviewOrders)
	}
	return errMalformed // Also a second Hello, and a kind that is unknown here.
}

func validViewport(v *pb.SetViewport) bool {
	return v.GetWestColumn() < world.Width && v.GetColumns() >= 1 && v.GetColumns() <= world.Width &&
		v.GetNorthRow() < world.Height && v.GetRows() >= 1 && v.GetRows() <= world.Height-v.GetNorthRow()
}

// order puts a command in the line for the match. A command that is repeated while the first one waits is
// not put there again: the result answers both.
func (s *socket) order(c *pb.Command) error {
	id, payload, err := EncodeCommand(c)
	switch {
	case errors.Is(err, ErrCommandID):
		return errMalformed // A result could not say which command it belongs to.
	case err != nil:
		return err
	}
	s.mu.Lock()
	known, full := s.unanswered[id], len(s.unanswered) >= maxUnanswered
	if !known && !full {
		s.unanswered[id] = true
	}
	s.mu.Unlock()
	switch {
	case known:
	case full:
		if !s.out.reply(result(id, kernel.RateLimited, 0)) {
			return errTooSlow
		}
	default:
		s.commands <- command{id, payload}
	}
	return nil
}

// submit gives the commands to the match, one after the other so that they keep their order.
func (s *socket) submit() error {
	var last kernel.Tick // When the command before this one runs.
	for {
		var c command
		select {
		case <-s.ctx.Done():
			return nil
		case c = <-s.commands:
		}
		// The match places a command further ahead if storing it took long. The one after it may be
		// quicker, and would overtake it.
		for s.match.Tick()+kernel.MinDelay < last {
			select {
			case <-s.ctx.Done():
				return nil
			case <-time.After(match.TickLength / 4):
			}
		}
		if !s.controlsSeat() {
			return errSeatLost
		}
		receipt, err := s.match.Submit(s.ctx, s.seat, store.SourceWeb, c.id, c.payload)
		switch {
		case s.ctx.Err() != nil:
			return nil
		case errors.Is(err, match.ErrStopped):
			return errMatchStopped
		case errors.Is(err, match.ErrRefused):
			s.answer(c.id, kernel.Malformed, 0) // An ID from so long ago that its result is forgotten.
		case err != nil:
			return err
		case receipt.Result != kernel.Waiting:
			s.answer(c.id, receipt.Result, 0)
		default: // View gets the result, or has it already.
			last = receipt.Tick
		}
	}
}

// answer sends the result of a command, if this socket waits for it.
func (s *socket) answer(id kernel.CommandID, r kernel.Result, tick kernel.Tick) {
	s.mu.Lock()
	waiting := s.unanswered[id]
	delete(s.unanswered, id)
	s.mu.Unlock()
	if waiting && r == kernel.InvalidTarget {
		s.gateway.config.Signals.InvalidTarget(s.ticket.Match, s.ticket.User, s.match.Tick())
	}
	if waiting && !s.out.reply(result(id, r, tick)) {
		s.end(errTooSlow)
	}
}

func result(id kernel.CommandID, r kernel.Result, tick kernel.Tick) *pb.ServerMessage {
	return &pb.ServerMessage{Message: &pb.ServerMessage_CommandResult{CommandResult: commandResult(id, r, tick)}}
}

func commandResult(id kernel.CommandID, r kernel.Result, tick kernel.Tick) *pb.CommandResult {
	return &pb.CommandResult{
		ClientCommandId: formatID(id),
		Code:            pb.CommandResultCode(r), // The numbers are the same.
		Tick:            uint32(tick),            //nolint:gosec // As in join.
	}
}

// View implements [match.Viewer]. It only puts messages into the outbox, and write turns them into bytes.
func (s *socket) View(feed *vision.Feed, ran []match.Ran) {
	if s.ctx.Err() != nil {
		return
	}
	if !s.controlsSeat() {
		s.end(errSeatLost)
		return
	}
	for _, r := range ran { // Before the view, so a player never sees the effect of a command that seems to wait.
		s.answer(r.ID, r.Result, r.Tick)
	}
	switch s.out.step() {
	case keepsUp:
		s.out.show(feed.Next())
	case behind:
		feed.Reset() // The next view is a snapshot. Until then nothing has to be built.
	case tooSlow:
		s.end(errTooSlow)
	}
}

// Over implements [match.Viewer]. The writer closes the socket once the client has been told.
func (s *socket) Over(over *pb.GameOver, ran []match.Ran) {
	s.over.Store(true)
	for _, r := range ran {
		s.answer(r.ID, r.Result, r.Tick)
	}
	s.out.finish(&pb.ServerMessage{Message: &pb.ServerMessage_GameOver{GameOver: over}})
}

// controlsSeat reports whether the player still controls the seat.
func (s *socket) controlsSeat() bool {
	seat, ok := seatOf(s.match.Seats(), s.ticket.User)
	return ok && seat == s.seat
}

func (s *socket) write() error {
	for {
		message, ok := s.out.next(s.ctx)
		if !ok {
			return nil
		}
		if err := s.send(message); err != nil {
			return err
		}
		if message.GetGameOver() != nil {
			return errGameOver
		}
	}
}

func (s *socket) send(message *pb.ServerMessage) error {
	data, err := proto.Marshal(message)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.wire, writeTimeout)
	defer cancel()
	if err := s.conn.Write(ctx, websocket.MessageBinary, data); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errTooSlow
		}
		return errGone
	}
	return nil
}

// watchSession ends the socket soon after the session or the account does. View notices sooner when the player has lost the
// seat, but not in a match that is paused.
func (s *socket) watchSession() error {
	return s.every(sessionEvery, func() error {
		if !s.controlsSeat() {
			return errSeatLost
		}
		ctx, cancel := context.WithTimeout(s.ctx, storeTimeout)
		defer cancel()
		_, err := s.gateway.config.Store.SessionUser(ctx, s.ticket.Session, time.Now())
		if errors.Is(err, store.ErrNotFound) {
			return errSessionEnded
		}
		return nil // Without a database nobody knows. The match stops soon too then, because its lease ends.
	})
}

// watchConnection notices a client that is gone without a word, or that stops in the middle of a message.
func (s *socket) watchConnection() error {
	return s.every(pingEvery, func() error {
		ctx, cancel := context.WithTimeout(s.wire, pongTimeout)
		defer cancel()
		if s.conn.Ping(ctx) != nil {
			return errNoAnswer
		}
		return nil
	})
}

// every calls check at a fixed pace until it fails or the socket ends.
func (s *socket) every(pause time.Duration, check func() error) error {
	ticker := time.NewTicker(pause)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-ticker.C:
			if err := check(); err != nil {
				return err
			}
		}
	}
}

// parseID reads a UUID in its usual form with small letters, which is what browsers make.
func parseID(text string) (id kernel.CommandID, ok bool) {
	digits := strings.ReplaceAll(text, "-", "")
	if len(digits) != 2*len(id) {
		return id, false
	}
	if _, err := hex.Decode(id[:], []byte(digits)); err != nil {
		return id, false
	}
	return id, formatID(id) == text
}

func formatID(id kernel.CommandID) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
