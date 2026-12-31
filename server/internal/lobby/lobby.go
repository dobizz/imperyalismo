package lobby

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	minNameLength, maxNameLength = 3, 60
	minSeats, maxSeats           = 2, 16
	// Active matches at once. See docs/design/monetization.md.
	freeMatches, premiumMatches = 2, 6
	// freeHistory is how long after its end a free player can look back at a match. For premium players it stays as long as
	// it is retained.
	freeHistory = 30 * 24 * time.Hour
	ticksPerDay = 24 * 60 * 60 * 5
	seedSize    = 32
)

// Refusal is why the lobby turned a request down. Its text is the code that the client receives.
type Refusal string

// Error implements error.
func (r Refusal) Error() string { return string(r) }

// The reasons for a refusal. A match that does not exist, or that the player may not know about,
// gives store.ErrNotFound instead.
const (
	ErrInvalidName     Refusal = "invalid_name"
	ErrInvalidDuration Refusal = "invalid_duration"
	ErrInvalidSeats    Refusal = "invalid_seats"
	ErrInvalidBots     Refusal = "invalid_bots"
	ErrPremiumRequired Refusal = "premium_required"
	ErrTooManyMatches  Refusal = "too_many_matches"
	ErrMatchFull       Refusal = "match_full"
	ErrMatchClosed     Refusal = "match_closed" // it is too late for this, or the match is just starting
	ErrTooFewNations   Refusal = "too_few_nations"
	ErrUnknownNation   Refusal = "unknown_nation"
	ErrNationTaken     Refusal = "nation_taken"
	ErrNotHost         Refusal = "not_host"
	ErrTooFewPlayers   Refusal = "too_few_players"
	ErrNoResults       Refusal = "no_results"      // the match goes on, ended before there were results, or is a tutorial
	ErrEliminated      Refusal = "eliminated"      // the player has lost in the match, and can never come back
	ErrLeft            Refusal = "left_match"      // the player has left the match after its start, and can never come back
	ErrInspected       Refusal = "inspected_match" // the player has looked into the match as a moderator
)

// Entitlements says what a player has paid for.
type Entitlements interface {
	Has(ctx context.Context, user store.UserID, key billing.Key, now time.Time) (bool, error)
}

// Config is what new matches are played with.
type Config struct {
	// Nations are the keys of the nations that players can get, in any order.
	Nations []string
	// NationNames holds the name of each nation by its key.
	NationNames map[string]string
	// Minor has the nations that are in every match and that no player can get.
	Minor          []Nation
	ContentHash    []byte
	RulesetVersion string
	// SeatsChanged may be nil. It is called after a seat of a match that has started has passed from a player to a bot or
	// from a bot to a player, before the player gets the answer.
	SeatsChanged func(context.Context, store.MatchID)
}

// Lobby creates matches and fills their seats. It is safe for concurrent use.
type Lobby struct {
	store        *store.Store
	entitlements Entitlements
	cfg          Config
	now          func() time.Time
}

// New returns a Lobby.
func New(s *store.Store, e Entitlements, cfg Config) *Lobby {
	cfg.Nations = slices.Compact(slices.Sorted(slices.Values(cfg.Nations)))
	return &Lobby{store: s, entitlements: e, cfg: cfg, now: time.Now}
}

// Settings are a host's choices for a new match.
type Settings struct {
	Name string
	// DurationDays is 7, 14 or 30, or 0 for a match without an end.
	DurationDays int
	// Seats counts the host and the bots too.
	Seats   int
	Private bool
	// Bots holds the level of each bot.
	Bots []string
}

func (l *Lobby) validate(s Settings) error {
	length := utf8.RuneCountInString(s.Name)
	switch {
	case length < minNameLength || length > maxNameLength || strings.ContainsFunc(s.Name, unprintable):
		return ErrInvalidName
	case !slices.Contains([]int{0, 7, 14, 30}, s.DurationDays):
		return ErrInvalidDuration
	case s.Seats < minSeats || s.Seats > maxSeats:
		return ErrInvalidSeats
	case len(s.Bots) >= s.Seats || slices.ContainsFunc(s.Bots, unknownLevel):
		return ErrInvalidBots
	case s.Seats > len(l.cfg.Nations):
		return ErrTooFewNations
	}
	return nil
}

// unprintable also covers invisible characters that could make one name look like another.
func unprintable(r rune) bool { return !unicode.IsPrint(r) }

func unknownLevel(level string) bool {
	return !slices.Contains([]string{"easy", "medium", "hard", "insane"}, level)
}

// Create makes a match with the player as its host, in seat 1.
func (l *Lobby) Create(ctx context.Context, host store.UserID, s Settings) (store.Match, error) {
	s.Name = strings.TrimSpace(s.Name)
	if err := l.validate(s); err != nil {
		return store.Match{}, err
	}
	if s.DurationDays == 0 {
		if err := l.require(ctx, host, billing.InfiniteMatch); err != nil {
			return store.Match{}, err
		}
	}
	limit, err := l.matchLimit(ctx, host)
	if err != nil {
		return store.Match{}, err
	}
	seed := make([]byte, seedSize)
	_, _ = rand.Read(seed) // It never fails: it ends the program instead.
	code := ""
	if s.Private {
		code = rand.Text()
	}
	id, err := l.store.CreateMatch(ctx, store.NewMatch{
		Name: s.Name, Host: host, DurationDays: s.DurationDays, EndTick: int64(s.DurationDays) * ticksPerDay,
		MaxSeats: s.Seats, Private: s.Private, InviteCode: code, BotLevels: s.Bots,
		RulesetVersion: l.cfg.RulesetVersion, ContentHash: l.cfg.ContentHash, Seed: seed,
	}, func(active int) error {
		if active >= limit {
			return ErrTooManyMatches
		}
		return nil
	})
	if err != nil {
		return store.Match{}, err
	}
	return l.store.Match(ctx, id)
}

// List returns the public matches that the player can join, the active matches they are in, and the last ones that are over.
// A free player gets only those that ended in the last 30 days.
func (l *Lobby) List(ctx context.Context, user store.UserID) (open, mine, finished []store.Match, err error) {
	if open, err = l.store.OpenMatches(ctx, user); err != nil {
		return nil, nil, nil, err
	}
	if mine, err = l.store.ActiveMatches(ctx, user); err != nil {
		return nil, nil, nil, err
	}
	premium, err := l.isPremium(ctx, user)
	if err != nil {
		return nil, nil, nil, err
	}
	var since time.Time
	if !premium {
		since = l.now().Add(-freeHistory)
	}
	finished, err = l.store.FinishedMatches(ctx, user, since)
	return open, mine, finished, err
}

// Match returns a match that the player is in, or a public one that the player could join: one that has not started, or one
// that has just started and still has a nation for somebody who comes late. Any other gives store.ErrNotFound, whether it
// exists or not. Who has left a match does not get to see it either.
//
// The seats of a match that has started are not for somebody who is not in it.
func (l *Lobby) Match(ctx context.Context, user store.UserID, id string) (store.Match, error) {
	if !ValidID(id) {
		return store.Match{}, store.ErrNotFound
	}
	m, err := l.store.Match(ctx, store.MatchID(id))
	if err != nil {
		return store.Match{}, err
	}
	if _, member := m.SeatOf(user); member || !m.Private && m.Status == store.StatusLobby {
		return m, nil
	}
	if m.Private || !m.TakesLateJoins() {
		return store.Match{}, store.ErrNotFound
	}
	left, err := l.store.HasLeft(ctx, m.ID, user)
	if err == nil && left {
		err = store.ErrNotFound
	}
	if err != nil {
		return store.Match{}, err
	}
	return m, nil
}

// SeatsWithAgents returns the numbers of the seats that are labelled because their player lets an agent play. Ask only for
// somebody who gets to see the seats.
func (l *Lobby) SeatsWithAgents(ctx context.Context, match store.MatchID) ([]int, error) {
	return l.store.SeatsWithAgents(ctx, match)
}

// Results returns how a match ended, for everybody with a seat in it, also those who lost early. Anybody else gets
// store.ErrNotFound. As long as the match is not over the answer is ErrNoResults, whatever happens in it. A free player gets
// ErrPremiumRequired once it has been over for 30 days.
func (l *Lobby) Results(ctx context.Context, user store.UserID, id string) (store.Match, store.Results, error) {
	m, err := l.Match(ctx, user, id)
	if err != nil {
		return store.Match{}, store.Results{}, err
	}
	if _, member := m.SeatOf(user); !member { // One that the player could join.
		return store.Match{}, store.Results{}, store.ErrNotFound
	}
	if m.Status != store.StatusFinished || m.Tutorial { // It counts for nothing.
		return store.Match{}, store.Results{}, ErrNoResults
	}
	if m.FinishedAt != nil && !m.FinishedAt.After(l.now().Add(-freeHistory)) {
		premium, err := l.isPremium(ctx, user)
		if err == nil && !premium {
			err = ErrPremiumRequired
		}
		if err != nil {
			return store.Match{}, store.Results{}, err
		}
	}
	r, err := l.store.Results(ctx, m.ID)
	if errors.Is(err, store.ErrNotFound) {
		err = ErrNoResults
	}
	return m, r, err
}

// Join gives the player a seat. In the first tenth of a match that runs, this is the one of a bot, with its nation as it is,
// and the server draws which. A player who already has a seat keeps it, so a repeated request does no harm, unless its nation
// has lost: then the answer is ErrEliminated for good. Who has left the match after its start gets ErrLeft for good, and who has
// opened the case of somebody in it as a moderator gets ErrInspected. A private
// match needs its invite code; without it the answer is store.ErrNotFound, the same as for a match that does not exist.
func (l *Lobby) Join(ctx context.Context, user store.UserID, id, inviteCode string) (store.Match, error) {
	if !ValidID(id) {
		return store.Match{}, store.ErrNotFound
	}
	limit, err := l.matchLimit(ctx, user)
	if err != nil {
		return store.Match{}, err
	}
	const alreadyIn = Refusal("already_in")
	late := false
	err = l.store.JoinMatch(ctx, store.MatchID(id), user, func(m store.Match, player store.Joiner) error {
		late = m.Status != store.StatusLobby
		seat, member := m.SeatOf(user)
		switch {
		case member && seat.Elimination != "":
			return ErrEliminated
		case member:
			return alreadyIn
		case m.Tutorial:
			return store.ErrNotFound // It is for one player.
		case m.Private && subtle.ConstantTimeCompare([]byte(inviteCode), []byte(m.InviteCode)) != 1:
			return store.ErrNotFound // First, so that no other answer gives the match away.
		case player.Left:
			return ErrLeft
		case late && !m.Young:
			return ErrMatchClosed
		case late && !m.TakesLateJoins() || !late && len(m.Seats) >= m.MaxSeats:
			return ErrMatchFull
		case player.Active >= limit:
			return ErrTooManyMatches
		}
		return nil
	})
	switch {
	case errors.Is(err, store.ErrNoBotSeat):
		return store.Match{}, ErrMatchFull
	case errors.Is(err, store.ErrInspected):
		return store.Match{}, ErrInspected
	case err != nil && !errors.Is(err, alreadyIn):
		return store.Match{}, err
	case err == nil && late:
		l.seatsChanged(ctx, store.MatchID(id))
	}
	return l.store.Match(ctx, store.MatchID(id))
}

func (l *Lobby) seatsChanged(ctx context.Context, id store.MatchID) {
	if l.cfg.SeatsChanged != nil {
		l.cfg.SeatsChanged(ctx, id)
	}
}

// JoinByCode is Join for a player who knows only the invite code. The code is as hard to guess as a
// session token, so finding the match by it gives nothing away.
func (l *Lobby) JoinByCode(ctx context.Context, user store.UserID, inviteCode string) (store.Match, error) {
	if !codePattern.MatchString(inviteCode) {
		return store.Match{}, store.ErrNotFound
	}
	id, err := l.store.InvitedMatch(ctx, inviteCode)
	if err != nil {
		return store.Match{}, err
	}
	return l.Join(ctx, user, string(id), inviteCode)
}

// Leave gives up the player's seat. In the lobby it is free again, together with a nation that was reserved, and if the host
// leaves, the match is cancelled for everyone.
//
// In a match that has started a bot takes the seat over, and the nation goes on as it is. The player can never come back, and
// a match that loses its host goes on without one. The tutorial ends for everybody instead, so the player can begin another. A player who has lost cannot leave, which gives ErrEliminated. It returns
// store.ErrNotFound unless the player is in the match.
func (l *Lobby) Leave(ctx context.Context, user store.UserID, id string) error {
	if !ValidID(id) {
		return store.ErrNotFound
	}
	started := false
	err := l.store.LeaveMatch(ctx, store.MatchID(id), user, func(m store.Match) (cancel bool, err error) {
		seat, member := m.SeatOf(user)
		started = m.Status == store.StatusRunning || m.Status == store.StatusPaused
		switch {
		case !member:
			return false, store.ErrNotFound
		case started && seat.Elimination != "":
			return false, ErrEliminated
		case !started && m.Status != store.StatusLobby:
			return false, ErrMatchClosed
		}
		return !started && m.Host == user, nil
	})
	if errors.Is(err, store.ErrEliminated) { // Just now.
		return ErrEliminated
	}
	if err == nil && started {
		l.seatsChanged(ctx, store.MatchID(id))
	}
	return err
}

// require returns ErrPremiumRequired if the player lacks the entitlement now.
func (l *Lobby) require(ctx context.Context, user store.UserID, key billing.Key) error {
	has, err := l.entitlements.Has(ctx, user, key, l.now())
	if err == nil && !has {
		return ErrPremiumRequired
	}
	return err
}

// matchLimit returns how many active matches the player may be in.
func (l *Lobby) matchLimit(ctx context.Context, user store.UserID) (int, error) {
	premium, err := l.isPremium(ctx, user)
	if premium {
		return premiumMatches, err
	}
	return freeMatches, err
}

// isPremium reports whether the player has premium now. The premium subscription gives both keys below and nothing else
// does, so either one shows a premium player.
func (l *Lobby) isPremium(ctx context.Context, user store.UserID) (bool, error) {
	for _, key := range []billing.Key{billing.InfiniteMatch, billing.NationPick} {
		if has, err := l.entitlements.Has(ctx, user, key, l.now()); has || err != nil {
			return has, err
		}
	}
	return false, nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// codePattern fits what rand.Text returns, also if it grows.
var codePattern = regexp.MustCompile(`^[A-Z2-7]{26,64}$`)

// ValidID keeps text that PostgreSQL would refuse as a UUID away from it.
func ValidID(id string) bool { return uuidPattern.MatchString(id) }
