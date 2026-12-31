package gateway

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/chat"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// historyLength is how many messages a client gets when it connects.
	historyLength = 100
	// historyRetry is the pause after the history could not be read.
	historyRetry = 5 * time.Second
	// maxTalk is how much of a player can wait for the database.
	maxTalk = 2 * chatBurst
)

// The chat never touches the match: it has no part in its state, its commands or its snapshots. The text is that of a
// stranger, so it is never in a log or in an error.

// room is the chat of one match. Whoever saves a message holds the lock until everybody has it, so all readers get the
// messages in the order in which they were saved, and nobody misses one while the history is read.
type room struct {
	users int // How many sockets and calls of agents have it. The lock of the gateway guards it.

	mu sync.Mutex
	// readers are the sockets that have the history, each with the seats that its player has muted.
	readers map[*socket][]int
}

// enterRoom returns the room of a match. The caller holds the lock.
func (g *Gateway) enterRoom(id store.MatchID) *room {
	r := g.rooms[id]
	if r == nil {
		r = &room{readers: map[*socket][]int{}}
		g.rooms[id] = r
	}
	r.users++
	return r
}

// leaveRoom forgets the room of a match with its last user. The caller holds the lock.
func (g *Gateway) leaveRoom(id store.MatchID, r *room) {
	r.users--
	if r.users == 0 {
		delete(g.rooms, id)
	}
}

// talk is what a player wants of the chat: to say something or to mute a nation.
type talk struct {
	nonce uint32
	say   *pb.SendChat
	mute  *pb.MuteNation
}

// hear puts what a player wants in the line for the database, for which nobody may wait here.
func (s *socket) hear(t talk) error {
	if !s.gateway.config.Limits.Chat(s.ticket.Match, s.seat) {
		return s.refuseChat(t.nonce)
	}
	select {
	case s.talk <- t:
		return nil
	default:
		return s.refuseChat(t.nonce)
	}
}

func (s *socket) refuseChat(nonce uint32) error {
	return s.answerChat(nonce, pb.ChatResultCode_CHAT_RESULT_CODE_RATE_LIMITED)
}

func (s *socket) answerChat(nonce uint32, code pb.ChatResultCode) error {
	if !s.out.reply(&pb.ServerMessage{Message: &pb.ServerMessage_ChatResult{
		ChatResult: &pb.ChatResult{Nonce: nonce, Code: code},
	}}) {
		return errTooSlow
	}
	return nil
}

// chat sends the history, and then carries out what the player wants, one after the other.
func (s *socket) chat() error {
	defer s.stopReading()
	for s.withRoom(s.sendHistory) != nil {
		select {
		case <-s.ctx.Done():
			return nil
		case <-time.After(historyRetry):
		}
	}
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case t := <-s.talk:
			code := chatResult(s.withRoom(func(ctx context.Context) error { return s.carryOut(ctx, t) }))
			if err := s.answerChat(t.nonce, code); err != nil {
				return err
			}
		}
	}
}

// withRoom does something while no other message of the match is saved, and logs why it could not be done.
func (s *socket) withRoom(do func(context.Context) error) error {
	return s.gateway.inRoom(s.ctx, s.ticket.Match, s.room, do)
}

func (g *Gateway) inRoom(within context.Context, id store.MatchID, r *room, do func(context.Context) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(within, storeTimeout)
	defer cancel()
	err := do(ctx)
	if err != nil && within.Err() == nil && !slices.ContainsFunc(chatRefusals, func(e error) bool { return errors.Is(err, e) }) {
		g.config.Logger.Error("chat failed", "match", string(id), "error", err)
	}
	return err
}

// chatRefusals are the errors that tell the writer something.
var chatRefusals = []error{
	chat.ErrText, store.ErrNotFound, store.ErrMuted, store.ErrNotGranted, store.ErrSaid, store.ErrSaidOther,
}

// stopReading takes the socket out of the room.
func (s *socket) stopReading() {
	s.room.mu.Lock()
	defer s.room.mu.Unlock()
	delete(s.room.readers, s)
}

func (s *socket) sendHistory(ctx context.Context) error {
	known, err := s.gateway.config.Store.Chat(ctx, s.ticket.Match, s.ticket.User, historyLength)
	if err != nil {
		return err
	}
	s.room.readers[s] = known.Muted
	s.tell(&pb.ServerMessage{Message: &pb.ServerMessage_ChatHistory{ChatHistory: viewHistory(s.match.Seats(), known)}})
	return nil
}

func viewHistory(seats []store.Seat, known store.Chat) *pb.ChatHistory {
	history := &pb.ChatHistory{}
	for _, m := range known.Messages {
		history.Messages = append(history.Messages, viewChat(seats, m))
	}
	for _, seat := range known.Muted {
		history.Muted = append(history.Muted, nationOf(seats, seat))
	}
	return history
}

// Talk is the chat of a match for an agent of a player.
type Talk struct {
	// Nation is the key of the player's nation.
	Nation string
	// History is what the browser of the player would get with a new connection.
	History *pb.ChatHistory
	// Writers has who wrote each message of the history.
	Writers []Writer
}

// Writer is who wrote a message. The seat does not say it: a player can leave, and another one take over the nation.
type Writer struct {
	// Own says that it was the player who reads.
	Own bool
	// Name is the display name from the seat list, or empty if the writer has none or does not play the nation any more.
	Name string
}

// Talk returns the chat for an agent. Right is not needed. It does not wait for the lock of the room, so no agent can hold up those
// who write. The errors are ErrNotHere and ErrNoSeat.
func (g *Gateway) Talk(ctx context.Context, at AgentSeat) (Talk, error) {
	running, _, err := g.find(at)
	if err != nil {
		return Talk{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	known, err := g.config.Store.Chat(ctx, at.Match, at.User, historyLength)
	if err != nil {
		return Talk{}, fmt.Errorf("read the chat for an agent: %w", err)
	}
	seats := running.Seats()
	writers := make([]Writer, len(known.Messages))
	for i, m := range known.Messages {
		writers[i].Own = m.Author == at.User
		for _, s := range seats {
			if s.No == m.Sender && s.User == m.Author && s.Controller == store.ControllerHuman {
				writers[i].Name = s.PlayerName
			}
		}
	}
	return Talk{Nation: nationOf(seats, at.No), History: viewHistory(seats, known), Writers: writers}, nil
}

// tell sends something about the chat. A client that does not take it in time is cut off.
func (s *socket) tell(message *pb.ServerMessage) {
	if !s.out.reply(message) {
		s.end(errTooSlow)
	}
}

// carryOut runs while the room is locked.
func (s *socket) carryOut(ctx context.Context, t talk) error {
	config, seats := s.gateway.config, s.match.Seats()
	if t.mute != nil {
		seat, ok := seatWith(seats, t.mute.GetNation())
		if !ok {
			return store.ErrNotFound
		}
		if err := config.Store.MuteChat(ctx, s.ticket.Match, s.ticket.User, seat, t.mute.GetMuted()); err != nil {
			return err
		}
		return s.sendHistory(ctx)
	}
	return s.gateway.say(ctx, message{s.room, s.ticket.Match, s.ticket.User, seats, t.say}, func(ctx context.Context, recipient int, text string) (store.ChatMessage, store.UserID, error) {
		return config.Store.SaveChat(ctx, s.ticket.Match, s.ticket.User, recipient, text)
	})
}

// message is what a player says, by a socket or an agent.
type message struct {
	room  *room
	match store.MatchID
	user  store.UserID
	seats []store.Seat
	say   *pb.SendChat
}

// say saves a message and gives it to everybody who may read it, also to the sockets of the sender. The room is locked.
func (g *Gateway) say(
	ctx context.Context, m message, save func(ctx context.Context, recipient int, text string) (store.ChatMessage, store.UserID, error),
) error {
	text, err := chat.Clean(m.say.GetBody())
	if err != nil {
		return err
	}
	recipient := 0
	if key := m.say.GetRecipient(); key != "" {
		var ok bool
		if recipient, ok = seatWith(m.seats, key); !ok || eliminated(m.seats, recipient) {
			return store.ErrNotFound
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The database may keep the message even if the sender leaves right now, so the others must still get it.
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	saved, reader, err := save(saving, recipient, text)
	if err != nil {
		return err
	}
	told := &pb.ServerMessage{Message: &pb.ServerMessage_ChatMessage{ChatMessage: viewChat(m.seats, saved)}}
	// First the sender, so whether others get it plays no part in when the sender does.
	for reading := range m.room.readers {
		if reading.ticket.User == m.user {
			reading.tell(told)
		}
	}
	for other, muted := range m.room.readers {
		mayRead := recipient == 0 || other.ticket.User == reader
		// The socket of somebody who has lost the seat may be open for one more moment.
		if other.ticket.User != m.user && mayRead && other.controlsSeat() && !slices.Contains(muted, saved.Sender) {
			other.tell(told)
		}
	}
	return nil
}

// chatResult is the answer to somebody who wrote.
func chatResult(err error) pb.ChatResultCode {
	switch {
	case err == nil:
		return pb.ChatResultCode_CHAT_RESULT_CODE_DONE
	case errors.Is(err, chat.ErrText):
		return pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_TEXT
	case errors.Is(err, store.ErrNotFound):
		return pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_NATION
	case errors.Is(err, store.ErrMuted):
		return pb.ChatResultCode_CHAT_RESULT_CODE_FORBIDDEN
	}
	return pb.ChatResultCode_CHAT_RESULT_CODE_FAILED
}

// Say writes a message for an agent of a player. The limits, the checks of the text, the sanctions of moderators and the readers
// are those of a socket, and the player sees the message at the browser too. Nobody is told that an agent wrote it. Repeating a
// message with the same ID stores nothing more. The errors are ErrNotHere, ErrNoSeat, ErrCommandID, ErrNotAllowed and ErrIDUsed.
func (g *Gateway) Say(ctx context.Context, at AgentSeat, clientID string, say *pb.SendChat) (pb.ChatResultCode, error) {
	running, seat, err := g.find(at)
	if err != nil {
		return 0, err
	}
	allowed := g.config.Limits.Agent(at.Match, seat) && g.config.Limits.AgentChat(at.Match, seat)
	id, ok := parseID(clientID)
	switch {
	case !ok:
		return 0, ErrCommandID
	case !allowed:
		return pb.ChatResultCode_CHAT_RESULT_CODE_RATE_LIMITED, nil
	}
	g.mu.Lock()
	r := g.enterRoom(at.Match)
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.leaveRoom(at.Match, r)
	}()
	from := store.AgentMessage{Right: at.Right, ID: store.CommandID(id)}
	err = g.inRoom(ctx, at.Match, r, func(ctx context.Context) error {
		return g.say(ctx, message{r, at.Match, at.User, running.Seats(), say}, func(ctx context.Context, recipient int, text string) (store.ChatMessage, store.UserID, error) {
			return g.config.Store.SaveAgentChat(ctx, at.Match, at.User, from, recipient, text)
		})
	})
	switch {
	case errors.Is(err, store.ErrSaid):
		return pb.ChatResultCode_CHAT_RESULT_CODE_DONE, nil
	case errors.Is(err, store.ErrSaidOther):
		return 0, ErrIDUsed
	case errors.Is(err, store.ErrNotGranted):
		return 0, ErrNotAllowed
	}
	return chatResult(err), nil
}

func viewChat(seats []store.Seat, m store.ChatMessage) *pb.ChatMessage {
	return &pb.ChatMessage{
		Sender: nationOf(seats, m.Sender), Recipient: nationOf(seats, m.Recipient), Body: m.Body, SentAt: m.SentAt.Unix(),
	}
}

// nationOf returns the key of the nation in a seat, or nothing for no seat.
func nationOf(seats []store.Seat, no int) string {
	for _, s := range seats {
		if s.No == no {
			return s.Nation
		}
	}
	return ""
}

// eliminated reports whether the nation of a seat has lost the game. Nobody reads what is written to it.
func eliminated(seats []store.Seat, no int) bool {
	return slices.ContainsFunc(seats, func(s store.Seat) bool { return s.No == no && s.Elimination != "" })
}

func seatWith(seats []store.Seat, nation string) (no int, ok bool) {
	for _, s := range seats {
		if nation != "" && s.Nation == nation {
			return s.No, true
		}
	}
	return 0, false
}
