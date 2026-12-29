package notify

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// The limits. They are for each player over all matches, so nobody can make the server send a flood to somebody else.
const (
	// Window is how long the first event waits for others to share its email.
	Window = time.Minute
	// MinGap is the least time between two emails.
	MinGap = 30 * time.Minute
	// MostPerDay is the most emails within any 24 hours.
	MostPerDay = 10

	day = 24 * time.Hour
	// scanEvery is the time between two looks at the matches.
	scanEvery = 10 * time.Second
	// tidyEvery is the time between two removals of what is not needed any more.
	tidyEvery = time.Hour
	// storeTimeout is the longest that a question to the database or a match may take, and sendTimeout that an email may.
	storeTimeout = 5 * time.Second
	sendTimeout  = 10 * time.Second
	// restAfterFailure is how long nothing is sent after the mail server failed. What happens meanwhile waits.
	restAfterFailure = 5 * time.Minute
)

// Match is a running match, as far as alerts need it.
type Match interface {
	News(ctx context.Context, seat kernel.Seat, after kernel.Tick) (match.News, kernel.Tick, error)
}

// Store is the part of the database that alerts need.
type Store interface {
	AlertSeats(ctx context.Context, matches []store.MatchID) ([]store.AlertSeat, error)
	ClaimAlertEmail(ctx context.Context, e store.AlertEmail, allow func(store.AlertSettings, []time.Time) bool) (store.AlertRecipient, bool, error)
	TidyAlerts(ctx context.Context, since time.Time) error
}

// ErrRefused reports an email that the mail server does not take because of its address. The next one may go through.
var ErrRefused = errors.New("the address is refused")

// Sender sends an email. An error must not contain the address or the text.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Config describes a Notifier. Clock and Logger may be nil.
type Config struct {
	Store Store
	// Matches returns the matches that run on this server.
	Matches func() map[store.MatchID]Match
	Sender  Sender
	// PublicURL is the address of the game in the browser, without a slash at the end.
	PublicURL string
	Clock     match.Clock
	Metrics   *telemetry.Alerts
	Logger    *slog.Logger
}

// Notifier sends the emails. Only Run uses it, in one goroutine, so a slow mail server delays emails and nothing else.
type Notifier struct {
	config Config
	// waiting has the players about whom there is something to send. It is only about players with a seat in a running match.
	waiting map[store.UserID]waiting
	restTo  time.Time
}

// waiting is what a player has not been told yet.
type waiting struct {
	since  time.Time
	events int64
}

// New returns a Notifier.
func New(config Config) *Notifier {
	if config.Clock == nil {
		config.Clock = match.SystemClock{}
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	return &Notifier{config: config, waiting: map[store.UserID]waiting{}}
}

// Run sends emails until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	tidied := n.config.Clock.Now()
	failing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.config.Clock.After(scanEvery):
		}
		err := n.scan(ctx)
		if ctx.Err() == nil && (err != nil) != failing { // Not every time again.
			failing = err != nil
			n.config.Logger.Warn("looking for alerts", "works", !failing, "error", err)
		}
		if now := n.config.Clock.Now(); now.Sub(tidied) >= tidyEvery {
			tidied = now
			if err := n.tidy(ctx, now); err != nil && ctx.Err() == nil {
				n.config.Logger.Warn("alerts not tidied", "error", err)
			}
		}
	}
}

func (n *Notifier) tidy(ctx context.Context, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	return n.config.Store.TidyAlerts(ctx, now.Add(-day))
}

// player is what there is to tell one player now.
type player struct {
	settings store.AlertSettings
	emailed  []time.Time
	news     map[store.MatchID]match.News
	marks    map[store.MatchID]int64
}

// parts returns what the player has chosen to hear, and how many events that is.
func (p *player) parts(chosen []string) (parts []part, events int64) {
	for id, news := range p.news {
		if counts := count(news, chosen); sum(counts) > 0 {
			parts = append(parts, part{id, counts})
			events += sum(counts)
		}
	}
	return parts, events
}

// scan looks once at all matches, and sends what is due.
func (n *Notifier) scan(ctx context.Context) error {
	players, err := n.look(ctx)
	if err != nil {
		return err // What waits goes on waiting.
	}
	now := n.config.Clock.Now()
	var due []store.UserID
	for user, p := range players {
		_, events := p.parts(p.settings.Email)
		if events == 0 {
			continue
		}
		w, ok := n.waiting[user]
		if !ok {
			w.since = now
		}
		w.events = events
		n.waiting[user] = w
		if now.Sub(w.since) >= Window && mayEmail(p.settings, p.emailed, now) {
			due = append(due, user)
		}
	}
	for user, w := range n.waiting {
		p := players[user]
		if p != nil {
			if _, events := p.parts(p.settings.Email); events > 0 {
				continue
			}
		}
		// The player came back or opted out, or a proposal is gone.
		n.config.Metrics.EmailDropped(w.events)
		delete(n.waiting, user)
	}
	slices.Sort(due)
	for _, user := range due {
		if ctx.Err() != nil || n.config.Clock.Now().Before(n.restTo) {
			return nil
		}
		if err := n.email(ctx, user, players[user]); err != nil {
			return err
		}
	}
	return nil
}

// look asks the running matches what is new for each player who wants emails.
func (n *Notifier) look(ctx context.Context) (map[store.UserID]*player, error) {
	matches := n.config.Matches()
	if len(matches) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	seats, err := n.config.Store.AlertSeats(ctx, slices.Sorted(maps.Keys(matches)))
	if err != nil {
		return nil, err
	}
	players := map[store.UserID]*player{}
	for _, seat := range seats {
		news, tick, err := matches[seat.Match].News(ctx, kernel.Seat(seat.Seat), kernel.Tick(seat.After)) //nolint:gosec // A seat number is small.
		switch {
		case errors.Is(err, match.ErrNotAway), errors.Is(err, match.ErrGameOver), errors.Is(err, match.ErrNoView), errors.Is(err, match.ErrStopped):
			continue
		case errors.Is(err, match.ErrPanic): // The others can go on.
			n.config.Logger.Error("no news from a match", "match", string(seat.Match), "error", err)
			continue
		case err != nil:
			return nil, err
		}
		p := players[seat.User]
		if p == nil {
			p = &player{settings: seat.Settings, emailed: seat.Emailed, news: map[store.MatchID]match.News{}, marks: map[store.MatchID]int64{}}
			players[seat.User] = p
		}
		p.news[seat.Match], p.marks[seat.Match] = news, int64(tick)
	}
	return players, nil
}

// mayEmail reports whether a player may get an email now.
func mayEmail(a store.AlertSettings, emailed []time.Time, now time.Time) bool {
	today := 0
	for _, at := range emailed {
		if now.Sub(at) < MinGap {
			return false
		}
		if now.Sub(at) < day {
			today++
		}
	}
	return today < MostPerDay && !isQuiet(a, now)
}

// email sends one player what waits. The error is one of the database.
func (n *Notifier) email(ctx context.Context, user store.UserID, p *player) error {
	now := n.config.Clock.Now()
	var parts []part
	var events int64
	claim, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	to, ok, err := n.config.Store.ClaimAlertEmail(claim, store.AlertEmail{User: user, At: now, Marks: p.marks, Since: now.Add(-day)},
		func(a store.AlertSettings, emailed []time.Time) bool { // As they are now, because sending to others took time.
			parts, events = p.parts(a.Email)
			return events > 0 && mayEmail(a, emailed, now)
		})
	if err != nil || !ok {
		return err // The next look sees what has changed.
	}
	delete(n.waiting, user)
	// Nobody sends it again, so it also goes out when the server stops, which waits for this.
	send, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	if err := n.config.Sender.Send(send, compose(n.config.PublicURL, to, parts)); err != nil {
		n.config.Metrics.EmailFailed()
		n.config.Logger.Warn("alert email not sent", "error", err)
		if !errors.Is(err, ErrRefused) {
			n.restTo = n.config.Clock.Now().Add(restAfterFailure)
		}
		return nil
	}
	n.config.Metrics.EmailSent(events)
	return nil
}
