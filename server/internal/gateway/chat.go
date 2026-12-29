package gateway

import (
	"context"
	"errors"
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
	sockets int // How many sockets have it. The lock of the gateway guards it.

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
	r.sockets++
	return r
}

// leaveRoom forgets the room of a match with its last socket. The caller holds the lock.
func (g *Gateway) leaveRoom(s *socket) {
	s.room.sockets--
	if s.room.sockets == 0 {
		delete(g.rooms, s.ticket.Match)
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
			code := pb.ChatResultCode_CHAT_RESULT_CODE_DONE
			switch err := s.withRoom(func(ctx context.Context) error { return s.carryOut(ctx, t) }); {
			case errors.Is(err, chat.ErrText):
				code = pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_TEXT
			case errors.Is(err, store.ErrNotFound):
				code = pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_NATION
			case errors.Is(err, store.ErrMuted):
				code = pb.ChatResultCode_CHAT_RESULT_CODE_FORBIDDEN
			case err != nil:
				code = pb.ChatResultCode_CHAT_RESULT_CODE_FAILED
			}
			if err := s.answerChat(t.nonce, code); err != nil {
				return err
			}
		}
	}
}

// withRoom does something while no other message of the match is saved, and logs why it could not be done.
func (s *socket) withRoom(do func(context.Context) error) error {
	s.room.mu.Lock()
	defer s.room.mu.Unlock()
	ctx, cancel := context.WithTimeout(s.ctx, storeTimeout)
	defer cancel()
	err := do(ctx)
	expected := errors.Is(err, chat.ErrText) || errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrMuted)
	if err != nil && s.ctx.Err() == nil && !expected {
		s.gateway.config.Logger.Error("chat failed", "match", string(s.ticket.Match), "error", err)
	}
	return err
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
	seats := s.match.Seats()
	history := &pb.ChatHistory{}
	for _, m := range known.Messages {
		history.Messages = append(history.Messages, viewChat(seats, m))
	}
	for _, seat := range known.Muted {
		history.Muted = append(history.Muted, nationOf(seats, seat))
	}
	s.room.readers[s] = known.Muted
	s.tell(&pb.ServerMessage{Message: &pb.ServerMessage_ChatHistory{ChatHistory: history}})
	return nil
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
	text, err := chat.Clean(t.say.GetBody())
	if err != nil {
		return err
	}
	recipient := 0
	if key := t.say.GetRecipient(); key != "" {
		var ok bool
		if recipient, ok = seatWith(seats, key); !ok || eliminated(seats, recipient) {
			return store.ErrNotFound
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The database may keep the message even if the sender leaves right now, so the others must still get it.
	saving, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	m, reader, err := config.Store.SaveChat(saving, s.ticket.Match, s.ticket.User, recipient, text)
	if err != nil {
		return err
	}
	message := &pb.ServerMessage{Message: &pb.ServerMessage_ChatMessage{ChatMessage: viewChat(seats, m)}}
	s.tell(message) // Whether others get it plays no part in when the sender does.
	for other, muted := range s.room.readers {
		mayRead := recipient == 0 || other.ticket.User == reader
		// The socket of somebody who has lost the seat may be open for one more moment.
		if other != s && mayRead && other.controlsSeat() && !slices.Contains(muted, m.Sender) {
			other.tell(message)
		}
	}
	return nil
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
