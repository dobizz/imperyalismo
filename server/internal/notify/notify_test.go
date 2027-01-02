package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// testClock shows the time that a test sets.
type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time                         { return c.now }
func (c *testClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// event is one thing that happened to a seat.
type event struct {
	seat kernel.Seat
	kind vision.EntryKind
	tick kernel.Tick
}

// testMatch answers like a match.Match, whose own tests are in its package.
type testMatch struct {
	events []event
	tick   kernel.Tick
	errs   map[kernel.Seat]error
}

func (m *testMatch) News(_ context.Context, seat kernel.Seat, after kernel.Tick) (match.News, kernel.Tick, error) {
	if err := m.errs[seat]; err != nil {
		return nil, 0, err
	}
	news := match.News{}
	for _, e := range m.events {
		if e.seat == seat && e.tick > after {
			news[e.kind]++
		}
	}
	return news, m.tick, nil
}

// outbox keeps what is sent.
type outbox struct {
	sent []Message
	err  error
}

func (o *outbox) Send(_ context.Context, m Message) error {
	if o.err != nil {
		return o.err
	}
	o.sent = append(o.sent, m)
	return nil
}

// post is a server with a match "one" and a match "two". Alice has seat 1 and Bob seat 2 in both.
type post struct {
	*testing.T
	pool       *pgxpool.Pool
	store      *store.Store
	alice, bob store.UserID
	matches    map[string]*testMatch
	ids        map[string]store.MatchID
	clock      *testClock
	mail       *outbox
	metrics    *telemetry.Metrics
	logs       *bytes.Buffer
	notifier   *Notifier
}

// noon is an ordinary time in winter.
var noon = time.Date(2027, 1, 12, 12, 0, 0, 0, time.UTC)

func newPost(t *testing.T) *post {
	t.Helper()
	pool := storetest.New(t)
	p := &post{
		T: t, pool: pool, store: store.New(pool), matches: map[string]*testMatch{}, ids: map[string]store.MatchID{},
		clock: &testClock{noon}, mail: &outbox{}, metrics: telemetry.NewMetrics(), logs: &bytes.Buffer{},
	}
	p.alice, p.bob = p.signIn("alice"), p.signIn("bob")
	for _, name := range []string{"one", "two"} {
		var id store.MatchID
		if err := pool.QueryRow(t.Context(), `
			INSERT INTO matches (name, status, ruleset_version, content_hash, seed)
			VALUES ($1, 'running', '1', '\x00', 'seed-seed-seed-seed') RETURNING id`, "SECRET "+name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		p.exec(`INSERT INTO match_seats (match_id, seat_no, user_id, controller, nation_key, picked)
			VALUES ($1, 1, $2, 'human', 'ming', true), ($1, 2, $3, 'human', 'venice', false)`, id, p.alice, p.bob)
		p.ids[name], p.matches[name] = id, &testMatch{errs: map[kernel.Seat]error{}}
	}
	p.restart()
	return p
}

// restart is what a new process knows: only what is in the database.
func (p *post) restart() {
	p.metrics = telemetry.NewMetrics()
	p.notifier = New(Config{
		Store: p.store, Sender: p.mail, PublicURL: "https://play.example", Clock: p.clock, Metrics: p.metrics.Alerts(),
		Logger: slog.New(slog.NewTextHandler(p.logs, nil)),
		Matches: func() map[store.MatchID]Match {
			running := map[store.MatchID]Match{}
			for name, m := range p.matches {
				running[p.ids[name]] = m
			}
			return running
		},
	})
}

func (p *post) signIn(name string) store.UserID {
	p.Helper()
	user, err := p.store.SignIn(p.Context(), store.Identity{Issuer: "i", Subject: name}, name+"@example.com")
	if err != nil {
		p.Fatal(err)
	}
	return user.ID
}

func (p *post) exec(sql string, args ...any) {
	p.Helper()
	if _, err := p.pool.Exec(p.Context(), sql, args...); err != nil {
		p.Fatal(err)
	}
}

func (p *post) choose(user store.UserID, a store.AlertSettings) {
	p.Helper()
	if a.TimeZone == "" {
		a.TimeZone = "UTC"
	}
	if err := p.store.SaveAlertSettings(p.Context(), user, a); err != nil {
		p.Fatal(err)
	}
}

var everything = []string{store.AlertWar, store.AlertSiege, store.AlertInsolvency, store.AlertProposal}

// happen lets something happen to a seat in a tick of its own.
func (p *post) happen(name string, seat kernel.Seat, list ...vision.EntryKind) {
	m := p.matches[name]
	for _, kind := range list {
		m.tick++
		m.events = append(m.events, event{seat, kind, m.tick})
	}
}

// pass looks at the matches every second for some time.
func (p *post) pass(d time.Duration) {
	p.Helper()
	for end := p.clock.now.Add(d); p.clock.now.Before(end); {
		p.clock.now = p.clock.now.Add(time.Second)
		p.look()
	}
}

func (p *post) look() {
	p.Helper()
	if err := p.notifier.scan(p.Context()); err != nil {
		p.Fatal(err)
	}
}

func (p *post) wantSent(what string, want int) {
	p.Helper()
	if got := len(p.mail.sent); got != want {
		p.Errorf("%s: %d emails, want %d", what, got, want)
	}
}

func (p *post) wantMetric(line string) {
	p.Helper()
	w := httptest.NewRecorder()
	p.metrics.Handler().ServeHTTP(w, httptest.NewRequestWithContext(p.Context(), http.MethodGet, "/metrics", nil))
	body, _ := io.ReadAll(w.Body)
	if !strings.Contains(string(body), "\n"+line+"\n") {
		p.Errorf("no line %q", line)
	}
}

// The first half of the check of the task.
func TestFiftyEventsInAMinuteSendOneMessage(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.choose(p.alice, store.AlertSettings{Email: everything})
	p.choose(p.bob, store.AlertSettings{Email: everything})
	p.look()
	for i := range 50 {
		p.happen([]string{"one", "two"}[i%2], 1, vision.WarDeclared)
		p.pass(time.Second)
	}
	p.happen("one", 2, vision.TownBesieged) // Bob has a minute of his own.
	p.pass(10 * time.Second)
	p.wantSent("a second before the minute is over", 0)
	p.pass(time.Second)
	p.wantSent("after a minute", 1)
	m := p.mail.sent[0]
	if m.To != "alice@example.com" || strings.Count(m.Text, "calls to arms: 25\n") != 2 {
		t.Errorf("the message is %+v", m)
	}
	p.happen("one", 1, vision.WarDeclared) // The 51st, a moment too late.
	p.pass(49 * time.Second)
	p.wantSent("before the minute of Bob is over", 1)
	p.pass(time.Second)
	p.wantSent("after it", 2)
	if m := p.mail.sent[1]; m.To != "bob@example.com" || !strings.Contains(m.Text, "Sieges of your towns: 1\n") || strings.Contains(m.Text, "Wars") {
		t.Errorf("the message to Bob is %+v", m)
	}
	p.pass(MinGap - 51*time.Second)
	p.wantSent("before half an hour is over", 2)
	p.pass(time.Second)
	p.wantSent("after half an hour", 3)
	if m := p.mail.sent[2]; m.To != "alice@example.com" || !strings.Contains(m.Text, "calls to arms: 1\n") {
		t.Errorf("the second message is %+v", m)
	}
	p.pass(2 * MinGap)
	p.wantSent("when nothing else happens", 3)
	p.wantMetric(`alert_messages_total{channel="email",outcome="sent"} 3`)
	p.wantMetric(`alert_events_total{channel="email",outcome="grouped"} 49`)
	p.wantMetric(`alert_events_total{channel="email",outcome="dropped"} 0`)
}

// The second half, for each kind.
func TestOnlyChosenKindsAreSent(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	all := func() { // Of each kind there is, chosen or not.
		for kind := vision.WarDeclared; kind <= vision.CargoCaptured; kind++ {
			p.happen("one", 1, kind)
		}
	}
	all()
	p.pass(2 * time.Minute)
	p.wantSent("a player who has chosen nothing", 0)
	p.choose(p.alice, store.AlertSettings{Browser: everything})
	p.pass(2 * time.Minute)
	p.wantSent("a player who wants only browser notifications", 0)

	want := map[string]string{
		store.AlertWar: "Wars, notices of war and calls to arms: 4", store.AlertSiege: "Sieges of your towns: 2",
		store.AlertInsolvency: "Insolvency and bankruptcy: 2", store.AlertProposal: "Proposals and questions that wait for your answer: 1",
	}
	for _, kind := range everything {
		p.exec("DELETE FROM alert_settings")
		p.exec("DELETE FROM alert_marks")
		p.choose(p.alice, store.AlertSettings{Email: []string{kind}})
		p.pass(2 * time.Minute)
		sent := p.mail.sent
		p.mail.sent = nil
		if len(sent) != 1 || !strings.Contains(sent[0].Text, "- "+want[kind]+"\n") || strings.Count(sent[0].Text, "\n- ") != 1 {
			t.Errorf("%s: %+v", kind, sent)
		}
		others := slices.DeleteFunc(slices.Clone(everything), func(k string) bool { return k == kind })
		p.exec("DELETE FROM alert_settings")
		p.exec("DELETE FROM alert_marks")
		p.choose(p.alice, store.AlertSettings{Email: others})
		p.pass(2 * time.Minute)
		if sent := p.mail.sent; len(sent) != 1 || strings.Contains(sent[0].Text, want[kind]) {
			t.Errorf("all but %s: %+v", kind, sent)
		}
		p.mail.sent = nil
	}
}

func TestOptingOutCountsAtOnce(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.choose(p.alice, store.AlertSettings{Email: everything})
	p.happen("one", 1, vision.WarDeclared, vision.TownBesieged)
	p.pass(Window)
	p.wantSent("before the minute is over", 0)
	p.choose(p.alice, store.AlertSettings{})
	p.pass(time.Hour)
	p.wantSent("after opting out", 0)
	p.wantMetric(`alert_events_total{channel="email",outcome="dropped"} 2`)

	// Also between looking and sending.
	for name, change := range map[string]func(){
		"opted out":   func() { p.choose(p.alice, store.AlertSettings{}) },
		"other kinds": func() { p.choose(p.alice, store.AlertSettings{Email: []string{store.AlertProposal}}) },
		"quiet now": func() {
			p.choose(p.alice, store.AlertSettings{Email: everything, Quiet: &store.QuietHours{From: 0, Until: 1439}})
		},
		"another sent": func() { p.exec("UPDATE alert_settings SET emailed_at = ARRAY[$1::timestamptz]", p.clock.now) },
		"no address":   func() { p.exec("UPDATE users SET email = NULL") },
		"suspended": func() {
			p.exec("INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'suspension', 'x')", p.alice)
		},
	} {
		p.exec("DELETE FROM sanctions")
		p.exec("DELETE FROM alert_settings")
		p.exec("UPDATE users SET email = 'alice@example.com'")
		p.choose(p.alice, store.AlertSettings{Email: everything})
		players := map[store.UserID]*player{p.alice: {news: map[store.MatchID]match.News{p.ids["one"]: {vision.WarDeclared: 1}}, marks: map[store.MatchID]int64{p.ids["one"]: 9}}}
		change()
		if err := p.notifier.email(t.Context(), p.alice, players[p.alice]); err != nil {
			t.Fatal(err)
		}
		p.wantSent(name, 0)
	}
}

func TestTurningEmailsOnTellsNothingOld(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.happen("one", 1, vision.WarDeclared)
	p.exec("UPDATE matches SET current_tick = 1 WHERE id = $1", p.ids["one"])
	p.choose(p.alice, store.AlertSettings{Email: []string{store.AlertWar}})
	p.pass(2 * time.Minute)
	p.wantSent("what was before", 0)
	p.happen("one", 1, vision.WarNotice)
	p.pass(2 * time.Minute)
	p.wantSent("what came after", 1)
}

func TestWhoGetsNoEmail(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	for name, change := range map[string]string{
		"suspended":     "INSERT INTO sanctions (user_id, kind, reason) SELECT id, 'suspension', 'x' FROM users",
		"banned":        "INSERT INTO sanctions (user_id, kind, reason) SELECT id, 'ban', 'x' FROM users",
		"barred":        "UPDATE users SET status = 'banned'",
		"no address":    "UPDATE users SET email = NULL",
		"lost":          "UPDATE match_seats SET eliminated_tick = 1, elimination = 'military'",
		"seat of a bot": "UPDATE match_seats SET controller = 'bot', bot_level = 'easy', user_id = NULL",
	} {
		p.happen("one", 1, vision.WarDeclared)
		p.choose(p.alice, store.AlertSettings{Email: everything})
		p.exec("DELETE FROM alert_marks")
		p.exec(change)
		p.pass(2 * time.Minute)
		p.wantSent(name, 0)
		p.exec("DELETE FROM sanctions")
		p.exec("UPDATE users SET status = 'active', email = 'alice@example.com'")
		p.exec("UPDATE match_seats SET eliminated_tick = NULL, elimination = NULL, controller = 'human', bot_level = NULL")
		p.exec("UPDATE match_seats SET user_id = $1 WHERE seat_no = 1", p.alice)
	}
	for _, err := range []error{match.ErrNotAway, match.ErrGameOver, match.ErrNoView, match.ErrStopped, match.ErrPanic} {
		p.matches["one"].errs[1] = err
		p.pass(2 * time.Minute)
		p.wantSent(err.Error(), 0)
	}
	p.matches["one"].errs[1] = nil
	p.pass(2 * time.Minute)
	p.wantSent("nothing in the way", 1)
}

// Whoever comes back reads it in the report.
func TestAVisitDropsWhatWaits(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.choose(p.alice, store.AlertSettings{Email: everything})
	p.happen("one", 1, vision.ProposalWaiting)
	p.pass(30 * time.Second)
	if err := p.store.SaveVisit(t.Context(), p.ids["one"], p.alice, 1); err != nil {
		t.Fatal(err)
	}
	p.pass(time.Hour)
	p.wantSent("after a visit", 0)
	p.wantMetric(`alert_events_total{channel="email",outcome="dropped"} 1`)
	p.happen("one", 1, vision.ProposalWaiting)
	p.pass(Window + time.Second)
	p.wantSent("after the next event", 1)
}

func TestMostEmailsPerDay(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.choose(p.alice, store.AlertSettings{Email: everything})
	hours := func(n int) {
		for range n * 60 {
			p.happen("one", 1, vision.ProposalWaiting) // Somebody proposes again and again.
			p.clock.now = p.clock.now.Add(time.Minute)
			p.look()
		}
	}
	hours(12)
	p.wantSent("half a day", MostPerDay)
	p.restart()
	hours(11)
	p.wantSent("nearly a day, with a restart", MostPerDay)
	hours(2)
	p.wantSent("the next day", MostPerDay+2) // The first ones are a day old by then.
	if last := p.mail.sent[MostPerDay].Text; !strings.Contains(last, "more than 99\n") {
		t.Errorf("what waited is told as %q", last)
	}
	if err := p.notifier.tidy(t.Context(), p.clock.now.Add(12*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := p.pool.QueryRow(t.Context(), "SELECT cardinality(emailed_at) FROM alert_settings").Scan(&left); err != nil || left != 2 {
		t.Errorf("%d times are left, %v", left, err)
	}
}

func TestQuietHoursHoldEmailsAcrossARestart(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.choose(p.alice, store.AlertSettings{Email: everything, TimeZone: "Asia/Manila", Quiet: &store.QuietHours{From: 22 * 60, Until: 7 * 60}})
	p.clock.now = time.Date(2027, 1, 12, 13, 59, 30, 0, time.UTC) // 21:59:30 there.
	p.happen("one", 1, vision.WarDeclared)
	p.look()
	p.pass(5 * time.Minute)
	p.wantSent("the minute ends in the quiet hours", 0)
	p.restart()
	p.happen("one", 1, vision.TownBesieged)
	p.clock.now = time.Date(2027, 1, 12, 22, 57, 0, 0, time.UTC)
	p.pass(3*time.Minute - time.Second)
	p.wantSent("a second before seven", 0)
	p.pass(time.Second)
	p.wantSent("at seven", 1)
	if text := p.mail.sent[0].Text; strings.Count(text, ": 1\n") != 2 {
		t.Errorf("the message is %q", text)
	}
}

func TestFailures(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.choose(p.alice, store.AlertSettings{Email: everything})
	p.choose(p.bob, store.AlertSettings{Email: everything})
	p.happen("one", 1, vision.WarDeclared)
	p.happen("one", 2, vision.WarDeclared)
	p.look()
	p.mail.err = errors.New("the mail server is down")
	p.pass(Window)
	p.wantMetric(`alert_messages_total{channel="email",outcome="failed"} 1`) // The other one waits.
	p.mail.err = nil
	p.pass(restAfterFailure - time.Second)
	p.wantSent("while it rests", 0)
	p.pass(2 * time.Second)
	p.wantSent("the one that waited", 1)

	p.clock.now = p.clock.now.Add(time.Hour)
	p.mail.err = ErrRefused
	p.happen("one", 1, vision.WarDeclared)
	p.happen("one", 2, vision.WarDeclared)
	p.look()
	p.pass(Window)
	p.wantMetric(`alert_messages_total{channel="email",outcome="failed"} 3`) // An address of one player stops nobody else.
	if strings.Contains(p.logs.String(), "@") {
		t.Errorf("an address is in the log: %s", p.logs)
	}

	p.matches["one"].errs[1] = context.DeadlineExceeded
	p.happen("one", 1, vision.WarDeclared)
	if err := p.notifier.scan(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a match that does not answer: %v", err)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.notifier.scan(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("without a database: %v", err)
	}
	if err := p.notifier.email(ended, p.alice, &player{}); !errors.Is(err, context.Canceled) {
		t.Errorf("claiming without a database: %v", err)
	}
	p.matches = nil
	p.look()
	p.wantSent("a server without matches", 1)
}

// flakyStore counts what Run does.
type flakyStore struct {
	Store
	looks, tidied int
	err           error
}

func (s *flakyStore) AlertSeats(context.Context, []store.MatchID) ([]store.AlertSeat, error) {
	if s.looks++; s.looks > 500 {
		s.err = nil
	}
	return nil, s.err
}

func (s *flakyStore) TidyAlerts(context.Context, time.Time) error { s.tidied++; return s.err }

func TestRun(t *testing.T) {
	wait.LongBubble(t, 4*time.Hour, func(t *testing.T) {
		var logs bytes.Buffer
		s := &flakyStore{err: errors.New("down")}
		n := New(Config{
			Store: s, Metrics: telemetry.NewMetrics().Alerts(), Logger: slog.New(slog.NewTextHandler(&logs, nil)),
			Matches: func() map[store.MatchID]Match { return map[store.MatchID]Match{"one": &testMatch{}} },
		})
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Hour+time.Second)
		defer cancel()
		n.Run(ctx)
		if s.looks != 720 || s.tidied != 2 {
			t.Errorf("%d looks, tidied %d times", s.looks, s.tidied)
		}
		if got := strings.Count(logs.String(), "looking for alerts"); got != 2 || !strings.Contains(logs.String(), "alerts not tidied") {
			t.Errorf("the log is %s", logs.String())
		}
		New(Config{}).config.Logger.Info("goes nowhere")
	})
}

// A message is an email that stays for ever, so it has numbers and links, and no name of anything in a match.
func TestMessageNamesNobody(t *testing.T) {
	t.Parallel()
	var parts []part
	for i := range 7 {
		parts = append(parts, part{store.MatchID(fmt.Sprintf("m%d", i)), map[string]int64{store.AlertWar: int64(i + 1)}})
	}
	parts[2].counts[store.AlertProposal] = 100
	got := compose("https://play.example", store.AlertRecipient{Address: "a@example.com", StopToken: "TOKEN"}, parts)
	want := `This happened to your nations in Imperyalismo while you were away.

- Wars, notices of war and calls to arms: 3
- Proposals and questions that wait for your answer: more than 99
https://play.example/match/m2

- Wars, notices of war and calls to arms: 7
https://play.example/match/m6

- Wars, notices of war and calls to arms: 6
https://play.example/match/m5

- Wars, notices of war and calls to arms: 5
https://play.example/match/m4

- Wars, notices of war and calls to arms: 4
https://play.example/match/m3

Matches with more news: 2

You get this because you chose it. Change what you get:
https://play.example/account
Stop all of these emails, without signing in:
https://play.example/alerts/stop#TOKEN
`
	if got.Text != want || got.To != "a@example.com" || got.StopURL != "https://play.example/alerts/stop#TOKEN" {
		t.Errorf("the message is %+v", got)
	}
}
