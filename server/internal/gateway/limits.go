package gateway

import (
	"math"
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
	// readBurst is how many reads the agents of a seat can make at once, and readEvery how often one more: 60 a minute. What they
	// read outside of a match counts in the same way for each player.
	readBurst = 20
	readEvery = time.Second
	// actionBurst is how many orders, dry runs and messages the agents of a seat can give at once, and actionEvery how often one
	// more: 20 a minute. Each one costs a token for messages too, and those that agents have to leave are for the browser.
	actionBurst = 5
	actionEvery = 3 * time.Second
	// callBurst is how many calls the agents of a player can make at once, and callEvery how often one more. Every call counts,
	// whatever becomes of it, also one that another limit refuses. It is far more than a seat can use.
	callBurst = 40
	callEvery = 250 * time.Millisecond
	// logBurst is how many pages of the log of its agents a player can read at once, and logEvery how often one more.
	logBurst = 20
	logEvery = time.Second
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
	readRate    = rate{readBurst, readEvery}
	actionRate  = rate{actionBurst, actionEvery}
	callRate    = rate{callBurst, callEvery}
	logRate     = rate{logBurst, logEvery}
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

// takeOrWait takes a token and returns 0, or takes none and returns how long it takes until there is one.
func (r rate) takeOrWait(full *time.Time, now time.Time) time.Duration {
	wait := r.wait(*full, now)
	if wait == 0 {
		r.spend(full, now)
	}
	return wait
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

// left returns how many tokens the bucket has.
func (r rate) left(full, now time.Time) int {
	if !full.After(now) {
		return r.burst
	}
	missing := (full.Sub(now) + r.every - 1) / r.every
	return max(0, r.burst-int(missing))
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
	// reads and actions are for the agents of the seat alone.
	reads, actions time.Time
}

// userLimits are the buckets of one player.
type userLimits struct{ tickets, reads, logs time.Time }

// Limits holds the token buckets of the seats and players. A bucket belongs to a seat and not to a
// connection, so a new connection does not fill it, and every way into a match can share it. It is kept in
// memory only, and a restart forgets it. It is safe for use by several goroutines.
//
// What it decides depends only on what the seat or player has sent, so it reveals nothing.
type Limits struct {
	now func() time.Time

	mu    sync.Mutex
	seats map[seatKey]*seatLimits
	users map[store.UserID]*userLimits
	// callers holds the bucket for all calls of the agents of a player, by the name of the player at the login service, because it
	// counts before anybody asks the database who that is.
	callers map[string]time.Time
	swept   time.Time
}

// NewLimits returns limits with full buckets. A nil clock is that of the system.
func NewLimits(now func() time.Time) *Limits {
	if now == nil {
		now = time.Now
	}
	return &Limits{now: now, seats: map[seatKey]*seatLimits{}, users: map[store.UserID]*userLimits{}, callers: map[string]time.Time{}}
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

// Budget is one of the limits of agents, by the name that they and their players read.
type Budget string

// The budgets of agents. Each is for a seat.
const (
	BudgetReads    Budget = "reads"
	BudgetActions  Budget = "actions"
	BudgetChat     Budget = "chat"
	BudgetDryRuns  Budget = "dry_runs"
	BudgetRequests Budget = "requests"
)

// need is a bucket from which an agent needs a token.
type need struct {
	budget Budget
	full   *time.Time
	// may is the bucket as the agent sees it, with fewer tokens than of has if it has to leave some.
	may, of rate
}

// needs returns the buckets for something that an agent does in a match. All but the first are those of the browser too, and the
// agent has to leave some of their tokens: half of those for messages and two of those for the chat. So however often it calls,
// the player at the browser can still act, and a socket is never closed for what an agent does.
func (s *seatLimits) needs(what Budget) []need {
	acts := []need{{BudgetActions, &s.actions, actionRate, actionRate}, {BudgetActions, &s.messages, agentRate, messageRate}}
	switch what {
	case BudgetReads:
		return []need{{BudgetReads, &s.reads, readRate, readRate}}
	case BudgetChat:
		return append(acts, need{BudgetChat, &s.chats, agentChat, chatRate})
	case BudgetDryRuns:
		return append(acts, need{BudgetDryRuns, &s.previews, previewRate, previewRate})
	}
	return acts
}

// Spent is the error for something that an agent may not do yet. It never happens.
type Spent struct {
	// Budget is the one that is used up.
	Budget Budget
	// Wait is how long it takes until nothing of this kind has to wait, if nobody uses the seat meanwhile.
	Wait time.Duration
}

func (s *Spent) Error() string { return "the budget for " + string(s.Budget) + " is used up" }

// longest returns the need that takes the longest to be met, and how long, or 0.
func longest(needs []need, now time.Time) (Budget, time.Duration) {
	budget, wait := Budget(""), time.Duration(0)
	for _, n := range needs {
		if w := n.may.wait(*n.full, now); w > wait {
			budget, wait = n.budget, w
		}
	}
	return budget, wait
}

// Agent takes the tokens for something that an agent does in a match: BudgetReads, BudgetActions, BudgetChat for a message or
// BudgetDryRuns. If one is missing it takes none, and returns a *Spent.
func (l *Limits) Agent(id store.MatchID, seat kernel.Seat, what Budget) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	needs := l.seat(seatKey{id, seat}).needs(what)
	if budget, wait := longest(needs, now); wait > 0 {
		return &Spent{budget, wait}
	}
	for _, n := range needs {
		n.of.spend(n.full, now)
	}
	return nil
}

// later returns the *Spent for something that had its tokens and still could not be done, because the server or the match has
// too much to do. That passes soon, but it needs new tokens.
func (l *Limits) later(key seatKey, what Budget) *Spent {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	_, wait := longest(l.seat(key).needs(what), now)
	return &Spent{what, max(wait, time.Second)}
}

// Left is how much of a budget the agents of a seat have.
type Left struct {
	Budget Budget
	Left   int
	Most   int
	// Full is how long it takes until all of it is back.
	Full time.Duration
}

// AgentsLeft returns what is left of the budgets for the agents of a seat. It takes nothing.
func (l *Limits) AgentsLeft(id store.MatchID, seat kernel.Seat) []Left {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	s := l.seats[seatKey{id, seat}]
	if s == nil {
		s = &seatLimits{}
	}
	var all []Left
	for _, what := range []Budget{BudgetReads, BudgetActions, BudgetChat} {
		needs := s.needs(what)
		most := math.MaxInt
		for _, n := range needs {
			most = min(most, n.may.burst)
		}
		one := Left{Budget: what, Left: most, Most: most}
		for _, n := range needs {
			one.Left = min(one.Left, n.may.left(*n.full, now))
			one.Full = max(one.Full, max(0, n.full.Sub(now))-time.Duration(n.may.burst-most)*n.may.every)
		}
		all = append(all, one)
	}
	return all
}

// AgentCall takes a token of a player, by the name at the login service, for a call of an agent. If there is none, it takes nothing
// and returns how long the next one takes.
func (l *Limits) AgentCall(subject string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	full := l.callers[subject]
	wait := callRate.takeOrWait(&full, now)
	l.callers[subject] = full
	return wait
}

// AgentRead takes a token for something that an agent reads which is not about a match, like AgentCall.
func (l *Limits) AgentRead(user store.UserID) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	return readRate.takeOrWait(&l.user(user).reads, now)
}

// ReadLog takes a token of a player for a page of the log of agents, like AgentCall.
func (l *Limits) ReadLog(user store.UserID) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	return logRate.takeOrWait(&l.user(user).logs, now)
}

// Chat takes a token of the seat for something to do with the chat, and reports whether there was one. Its message has
// cost one of the others before.
func (l *Limits) Chat(id store.MatchID, seat kernel.Seat) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	return chatRate.take(&l.seat(seatKey{id, seat}).chats, now)
}

// Preview takes a token of the seat for a preview of its standing orders, or for the order of an agent that is tried before the
// player is asked, and reports whether there was one. Its message has cost one of the others before.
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
	return ticketRate.takeOrWait(&l.user(user).tickets, now)
}

// user returns the buckets of a player. The caller holds the lock.
func (l *Limits) user(id store.UserID) *userLimits {
	u := l.users[id]
	if u == nil {
		u = &userLimits{}
		l.users[id] = u
	}
	return u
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
			!s.previews.After(now) && !s.opens.After(now) && !s.strikes.After(now) &&
			!s.reads.After(now) && !s.actions.After(now) {
			delete(l.seats, key)
		}
	}
	for id, u := range l.users {
		if !u.tickets.After(now) && !u.reads.After(now) && !u.logs.After(now) {
			delete(l.users, id)
		}
	}
	for subject, full := range l.callers {
		if !full.After(now) {
			delete(l.callers, subject)
		}
	}
	return now
}
