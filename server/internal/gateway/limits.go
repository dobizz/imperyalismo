package gateway

import (
	"sync"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// The rate limits. Why they are what they are is in docs/design/architecture.md.
const (
	// messageBurst is how many messages a seat can send at once, and messageEvery how often it gains one.
	// A client that reconnects sends up to maxUnanswered commands at once, which leaves room to spare.
	messageBurst = 100
	messageEvery = 50 * time.Millisecond
	// excessBurst is how many messages beyond those a seat can send before its socket closes, and
	// excessEvery how often it may send one more.
	excessBurst = 200
	excessEvery = 50 * time.Millisecond
	// chatBurst is how many chat messages and mutes a seat can send at once, and chatEvery how often one more.
	chatBurst = 5
	chatEvery = 3 * time.Second
	// previewBurst is how many previews of its standing orders, or orders that an agent only tries, a seat can ask for at
	// once, and previewEvery how often one more. A client that waits for a pause in typing stays below that.
	previewBurst = 3
	previewEvery = time.Second
	// openBurst is how many sockets a seat can open at once, and openEvery how often it may open one more.
	openBurst = 10
	openEvery = 3 * time.Second
	// strikeBurst is how many sockets of a seat can close over malformed input before it may not open
	// another, and strikeEvery how long it takes to forget one of them.
	strikeBurst = 5
	strikeEvery = time.Minute
	// ticketBurst is how many tickets a player can ask for at once, and ticketEvery how often one more.
	ticketBurst = 20
	ticketEvery = 2 * time.Second
	// sweepEvery is the time between two looks for buckets that can be forgotten.
	sweepEvery = time.Minute
)

var (
	messageRate = rate{messageBurst, messageEvery}
	agentRate   = rate{messageBurst / 2, messageEvery}
	excessRate  = rate{excessBurst, excessEvery}
	chatRate    = rate{chatBurst, chatEvery}
	agentChat   = rate{chatBurst - 2, chatEvery}
	previewRate = rate{previewBurst, previewEvery}
	openRate    = rate{openBurst, openEvery}
	strikeRate  = rate{strikeBurst, strikeEvery}
	ticketRate  = rate{ticketBurst, ticketEvery}
)

// rate describes a token bucket that holds burst tokens and gains one every interval. The bucket itself is
// only the time at which it is full again, so the zero time is a full bucket.
type rate struct {
	burst int
	every time.Duration
}

// wait returns how long it takes until the bucket has a token, or 0 if it has one.
func (r rate) wait(full, now time.Time) time.Duration {
	// The one taken from the other, because the zero time is too long ago for a Duration.
	at := full.Add(-time.Duration(r.burst-1) * r.every)
	if !at.After(now) {
		return 0
	}
	return at.Sub(now)
}

// take takes a token, if there is one.
func (r rate) take(full *time.Time, now time.Time) bool {
	if r.wait(*full, now) > 0 {
		return false
	}
	r.spend(full, now)
	return true
}

// spend takes a token. An empty bucket stays empty.
func (r rate) spend(full *time.Time, now time.Time) {
	if full.Before(now) {
		*full = now
	}
	*full = full.Add(r.every)
	if most := now.Add(time.Duration(r.burst) * r.every); full.After(most) {
		*full = most
	}
}

// Verdict says what to do with a message of a client.
type Verdict int

const (
	// Allowed means that the seat had a token for the message.
	Allowed Verdict = iota
	// Limited means that the message must not be acted on. The sender may try again later.
	Limited
	// Flooding means that the sender goes on far beyond its limit and must be cut off.
	Flooding
)

// seatLimits are the buckets of one seat of a match.
type seatLimits struct {
	messages, excess, chats, previews, opens, strikes time.Time
}

// Limits holds the token buckets of the seats and players. A bucket belongs to a seat and not to a
// connection, so a new connection does not fill it, and every way into a match can share it. It is kept in
// memory only, and a restart forgets it. It is safe for use by several goroutines.
//
// What it decides depends only on what the seat or player has sent, so it reveals nothing.
type Limits struct {
	now func() time.Time

	mu    sync.Mutex
	seats map[seatKey]*seatLimits
	// tickets holds the bucket of each player who asked for a ticket lately.
	tickets map[store.UserID]time.Time
	swept   time.Time
}

// NewLimits returns limits with full buckets. A nil clock is that of the system.
func NewLimits(now func() time.Time) *Limits {
	if now == nil {
		now = time.Now
	}
	return &Limits{now: now, seats: map[seatKey]*seatLimits{}, tickets: map[store.UserID]time.Time{}}
}

// Message takes a token of the seat for one message.
func (l *Limits) Message(id store.MatchID, seat kernel.Seat) Verdict {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.seat(seatKey{id, seat})
	switch {
	case messageRate.take(&s.messages, now):
		return Allowed
	case excessRate.take(&s.excess, now):
		return Limited
	}
	return Flooding
}

// Agent takes a token of the seat for one order of an agent, and reports whether there was one. It is one of those of Message,
// so browser and agent share them, but the agent has to leave messageBurst/2 of them. So however often it calls, the player at
// the browser can still give orders, and a socket is never closed for what an agent does.
func (l *Limits) Agent(id store.MatchID, seat kernel.Seat) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.seat(seatKey{id, seat})
	if agentRate.wait(s.messages, now) > 0 {
		return false
	}
	messageRate.spend(&s.messages, now)
	return true
}

// Chat takes a token of the seat for something to do with the chat, and reports whether there was one. Its message has
// cost one of the others before.
func (l *Limits) Chat(id store.MatchID, seat kernel.Seat) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	return chatRate.take(&l.seat(seatKey{id, seat}).chats, now)
}

// AgentChat takes a token of the seat for a message that an agent writes, and reports whether there was one. It is one of those of
// Chat, but the agent has to leave two of them, so that the player can still write.
func (l *Limits) AgentChat(id store.MatchID, seat kernel.Seat) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.seat(seatKey{id, seat})
	if agentChat.wait(s.chats, now) > 0 {
		return false
	}
	chatRate.spend(&s.chats, now)
	return true
}

// Preview takes a token of the seat for a preview of its standing orders, or for an order that an agent only tries, and
// reports whether there was one. Its message has cost one of the others before.
func (l *Limits) Preview(id store.MatchID, seat kernel.Seat) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	return previewRate.take(&l.seat(seatKey{id, seat}).previews, now)
}

// open counts a new socket of a seat. If there may not be one yet, it counts nothing and returns how long
// the seat has to wait.
func (l *Limits) open(key seatKey) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.seat(key)
	wait := s.openWait(now)
	if wait == 0 {
		openRate.spend(&s.opens, now)
	}
	return wait
}

// openWait returns how long a seat has to wait before it may open a socket, or 0.
func (l *Limits) openWait(key seatKey) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.seats[key]
	if s == nil {
		return 0
	}
	return s.openWait(now)
}

func (s *seatLimits) openWait(now time.Time) time.Duration {
	return max(openRate.wait(s.opens, now), strikeRate.wait(s.strikes, now))
}

// malformed counts a socket of a seat that closed over what the client sent.
func (l *Limits) malformed(key seatKey) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	strikeRate.spend(&l.seat(key).strikes, now)
}

// ticket takes a token of a player for a ticket. If there is none, it returns how long the next one takes.
func (l *Limits) ticket(user store.UserID) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	full := l.tickets[user]
	if wait := ticketRate.wait(full, now); wait > 0 {
		return wait
	}
	ticketRate.spend(&full, now)
	l.tickets[user] = full
	return 0
}

// seat returns the buckets of a seat. The caller holds the lock.
func (l *Limits) seat(key seatKey) *seatLimits {
	s := l.seats[key]
	if s == nil {
		s = &seatLimits{}
		l.seats[key] = s
	}
	return s
}

// clock returns the time, and now and then forgets everything whose buckets are full again, which is the
// same as never having been there. So memory holds only who was busy in the last few minutes, and a match
// that is gone leaves nothing behind. The caller holds the lock.
func (l *Limits) clock() time.Time {
	now := l.now()
	if now.Sub(l.swept) < sweepEvery {
		return now
	}
	l.swept = now
	for key, s := range l.seats {
		if !s.messages.After(now) && !s.excess.After(now) && !s.chats.After(now) &&
			!s.previews.After(now) && !s.opens.After(now) && !s.strikes.After(now) {
			delete(l.seats, key)
		}
	}
	for user, full := range l.tickets {
		if !full.After(now) {
			delete(l.tickets, user)
		}
	}
	return now
}
