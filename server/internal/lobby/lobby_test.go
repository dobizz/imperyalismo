package lobby

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const unknownMatch = "00000000-0000-4000-8000-000000000000"

// club is a lobby with a database of its own.
type club struct {
	*Lobby
	t       *testing.T
	pool    *pgxpool.Pool
	billing *billing.Entitlements
}

func newClub(t *testing.T) *club {
	t.Helper()
	pool := storetest.New(t)
	s := store.New(pool)
	e := billing.NewEntitlements(s)
	return &club{New(s, e, Config{Nations: fixtureNations(24), ContentHash: []byte("hash"), RulesetVersion: "1"}), t, pool, e}
}

// fixtureNations returns made-up nation keys, out of order and with one of them twice.
func fixtureNations(n int) []string {
	keys := []string{"nation_01"}
	for i := n; i > 0; i-- {
		keys = append(keys, fmt.Sprintf("nation_%02d", i))
	}
	return keys
}

func (c *club) player(name string) store.UserID {
	c.t.Helper()
	user, err := c.store.SignIn(c.t.Context(), store.Identity{Issuer: "i", Subject: name}, "")
	if err != nil {
		c.t.Fatal(err)
	}
	return user.ID
}

func (c *club) players(prefix string, n int) []store.UserID {
	c.t.Helper()
	ids := make([]store.UserID, n)
	for i := range ids {
		ids[i] = c.player(fmt.Sprint(prefix, i))
	}
	return ids
}

func (c *club) grant(user store.UserID, keys ...billing.Key) {
	c.t.Helper()
	for _, key := range keys {
		if err := c.billing.Grant(c.t.Context(), user, key, "test", time.Now().Add(-time.Hour), 0); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *club) exec(sql string, args ...any) {
	c.t.Helper()
	if _, err := c.pool.Exec(c.t.Context(), sql, args...); err != nil {
		c.t.Fatal(err)
	}
}

func (c *club) create(host store.UserID, change func(*Settings)) store.Match {
	c.t.Helper()
	settings := Settings{Name: "A test match", DurationDays: 7, Seats: 16}
	if change != nil {
		change(&settings)
	}
	m, err := c.Create(c.t.Context(), host, settings)
	if err != nil {
		c.t.Fatal(err)
	}
	return m
}

func (c *club) join(user store.UserID, m store.Match) error {
	_, err := c.Join(c.t.Context(), user, string(m.ID), m.InviteCode)
	return err
}

func (c *club) reload(m store.Match) store.Match {
	c.t.Helper()
	m, err := c.store.Match(c.t.Context(), m.ID)
	if err != nil {
		c.t.Fatal(err)
	}
	return m
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: error = %v, want %v", what, got, want)
	}
}

// race runs do n times at once and returns how often each error came back.
func race(t *testing.T, n int, do func(i int) error) map[error]int {
	t.Helper()
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = do(i)
		})
	}
	close(start)
	wait.Done(t, 2*time.Minute, "all at once", wg.Wait)
	counts := map[error]int{}
	for _, err := range errs {
		var refusal Refusal
		if errors.As(err, &refusal) {
			err = refusal
		}
		counts[err]++
	}
	return counts
}

func TestCreate(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host := c.player("host")
	m := c.create(host, func(s *Settings) {
		s.Name, s.DurationDays, s.Seats, s.Bots = "  Ōsaka & friends ", 14, 4, []string{"easy", "insane"}
	})
	if m.Name != "Ōsaka & friends" || m.Host != host || m.Status != "lobby" || m.DurationDays != 14 ||
		m.MaxSeats != 4 || m.Private || m.InviteCode != "" || m.CreatedAt.IsZero() {
		t.Errorf("match = %+v", m)
	}
	want := []store.Seat{
		{No: 1, User: host, Controller: "human"},
		{No: 2, Controller: "bot", BotLevel: "easy"},
		{No: 3, Controller: "bot", BotLevel: "insane"},
	}
	if !slices.Equal(m.Seats, want) {
		t.Errorf("seats = %+v, want %+v", m.Seats, want)
	}
	var endTick int64
	var seed, hash []byte
	var ruleset string
	if err := c.pool.QueryRow(t.Context(), "SELECT end_tick, seed, content_hash, ruleset_version FROM matches").
		Scan(&endTick, &seed, &hash, &ruleset); err != nil {
		t.Fatal(err)
	}
	if endTick != 6_048_000 || len(seed) != 32 || string(hash) != "hash" || ruleset != "1" {
		t.Errorf("end tick %d, seed of %d bytes, hash %q, ruleset %q", endTick, len(seed), hash, ruleset)
	}
	if string(seed) == string(make([]byte, 32)) {
		t.Error("the seed is all zero")
	}
}

func TestCreateRefusesBadSettings(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host := c.player("host")
	for _, tt := range []struct {
		name   string
		change func(*Settings)
		want   error
	}{
		{"short name", func(s *Settings) { s.Name = " ab " }, ErrInvalidName},
		{"long name", func(s *Settings) { s.Name = strings.Repeat("é", 61) }, ErrInvalidName},
		{"line break", func(s *Settings) { s.Name = "one\ntwo" }, ErrInvalidName},
		{"invisible character", func(s *Settings) { s.Name = "one\u202etwo" }, ErrInvalidName},
		{"null character", func(s *Settings) { s.Name = "one\x00two" }, ErrInvalidName},
		{"length", func(s *Settings) { s.DurationDays = 8 }, ErrInvalidDuration},
		{"negative length", func(s *Settings) { s.DurationDays = -7 }, ErrInvalidDuration},
		{"one seat", func(s *Settings) { s.Seats = 1 }, ErrInvalidSeats},
		{"17 seats", func(s *Settings) { s.Seats = 17 }, ErrInvalidSeats},
		{"bot level", func(s *Settings) { s.Bots = []string{"godlike"} }, ErrInvalidBots},
		{"no seat for the host", func(s *Settings) { s.Seats, s.Bots = 2, []string{"easy", "easy"} }, ErrInvalidBots},
		{"infinite", func(s *Settings) { s.DurationDays = 0 }, ErrPremiumRequired},
	} {
		settings := Settings{Name: "A test match", DurationDays: 7, Seats: 16}
		tt.change(&settings)
		_, err := c.Create(t.Context(), host, settings)
		wantErr(t, tt.name, err, tt.want)
	}
	_, err := New(c.store, c.billing, Config{Nations: fixtureNations(3)}).
		Create(t.Context(), host, Settings{Name: "A test match", DurationDays: 7, Seats: 4})
	wantErr(t, "more seats than nations", err, ErrTooFewNations)

	c.create(host, func(s *Settings) { s.Name = strings.Repeat("é", 60) })
}

func TestInfiniteMatchNeedsPremiumOnlyToHost(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, guest := c.player("host"), c.player("guest")
	infinite := func(s *Settings) { s.DurationDays = 0 }

	c.grant(host, billing.NationPick)
	_, err := c.Create(t.Context(), host, Settings{Name: "For ever", Seats: 2})
	wantErr(t, "hosting with another entitlement", err, ErrPremiumRequired)

	c.grant(host, billing.InfiniteMatch)
	m := c.create(host, infinite)
	if m.DurationDays != 0 {
		t.Errorf("length = %d days", m.DurationDays)
	}
	if err := c.join(guest, m); err != nil {
		t.Errorf("a free player joining: %v", err)
	}
	c.now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	_, err = c.Create(t.Context(), host, Settings{Name: "For ever", Seats: 2})
	wantErr(t, "hosting before the entitlement starts", err, ErrPremiumRequired)
}

// Hosting is checked at the moment of use, and starting the match is one.
func TestStartingAnInfiniteMatchNeedsPremium(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, guest := c.player("host"), c.player("guest")
	c.grant(host, billing.InfiniteMatch)
	m := c.create(host, func(s *Settings) { s.DurationDays = 0 })
	_, err := c.Start(t.Context(), host, string(m.ID))
	wantErr(t, "alone", err, ErrTooFewPlayers)
	if err := c.join(guest, m); err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Now().Add(-2 * time.Hour) } // The entitlement does not hold then.
	before := c.reload(m)
	_, err = c.Start(t.Context(), host, string(m.ID))
	wantErr(t, "without the entitlement", err, ErrPremiumRequired)
	if after := c.reload(m); !reflect.DeepEqual(after, before) || after.Status != store.StatusLobby {
		t.Errorf("the match changed from %+v to %+v", before, after)
	}
	_, err = c.Start(t.Context(), guest, string(m.ID))
	wantErr(t, "a guest", err, ErrNotHost) // It does not hear what the host has paid for.
	c.entitlements = brokenBilling{billing.InfiniteMatch}
	_, err = c.Start(t.Context(), host, string(m.ID))
	wantErr(t, "without billing", err, errBroken)

	c.entitlements = c.billing
	c.now = time.Now
	if started, err := c.Start(t.Context(), host, string(m.ID)); err != nil || started.Status != store.StatusStarting {
		t.Errorf("started %+v, %v", started, err)
	}

	timed := c.create(guest, func(s *Settings) { s.Bots = []string{"easy"} })
	if _, err := c.Start(t.Context(), guest, string(timed.ID)); err != nil {
		t.Errorf("a timed match: %v", err)
	}
}

func TestActiveMatchLimit(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	hosts := c.players("host", 8)
	var matches []store.Match
	for _, host := range hosts {
		matches = append(matches, c.create(host, nil))
	}
	for _, tt := range []struct {
		name  string
		keys  []billing.Key
		limit int
	}{
		{"free", nil, 2},
		{"agent add-on", []billing.Key{billing.MCPAccess}, 2},
		{"infinite matches", []billing.Key{billing.InfiniteMatch}, 6},
		{"nation pick", []billing.Key{billing.NationPick}, 6},
	} {
		user := c.player(tt.name)
		c.grant(user, tt.keys...)
		for i, m := range matches {
			var want error
			if i >= tt.limit {
				want = ErrTooManyMatches
			}
			wantErr(t, fmt.Sprintf("%s: match %d", tt.name, i+1), c.join(user, m), want)
		}
		_, err := c.Create(t.Context(), user, Settings{Name: "One more", DurationDays: 7, Seats: 2})
		wantErr(t, tt.name+": hosting one more", err, ErrTooManyMatches)
	}

	// Only matches that go on count.
	user := c.player("free")
	c.exec("UPDATE matches SET status = 'finished' WHERE id = $1", matches[0].ID)
	if err := c.join(user, matches[2]); err != nil {
		t.Errorf("after a match finished: %v", err)
	}
	wantErr(t, "at the limit again", c.join(user, matches[3]), ErrTooManyMatches)
	c.exec("UPDATE match_seats SET eliminated_tick = 5, elimination = 'resigned' WHERE match_id = $1 AND user_id = $2", matches[1].ID, user)
	if err := c.join(user, matches[3]); err != nil {
		t.Errorf("after an elimination: %v", err)
	}
}

func TestJoin(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, alice, bob := c.player("host"), c.player("alice"), c.player("bob")
	m := c.create(host, func(s *Settings) { s.Seats, s.Bots = 3, []string{"hard"} })

	joined, err := c.Join(t.Context(), alice, string(m.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	if seat, ok := joined.SeatOf(alice); !ok || seat.No != 3 || seat.Controller != "human" {
		t.Errorf("seat = %+v, %v", seat, ok)
	}
	again, err := c.Join(t.Context(), alice, string(m.ID), "")
	if err != nil || !slices.Equal(again.Seats, joined.Seats) {
		t.Errorf("joining twice = %+v, %v", again.Seats, err)
	}
	wantErr(t, "full", c.join(bob, m), ErrMatchFull)

	other := c.create(host, nil)
	c.exec("UPDATE matches SET status = 'starting' WHERE id = $1", other.ID)
	wantErr(t, "started", c.join(bob, other), ErrMatchClosed)
	for _, id := range []string{unknownMatch, "", "nonsense", strings.ToUpper(string(m.ID)) + "0"} {
		_, err := c.Join(t.Context(), bob, id, "")
		wantErr(t, "unknown match "+id, err, store.ErrNotFound)
	}
	c.exec("UPDATE users SET status = 'deleted' WHERE id = $1", bob)
	wantErr(t, "deleted account", c.join(bob, m), store.ErrNotFound)
}

// A stranger must not learn that a private match exists, whatever state it or they are in.
func TestPrivateMatchLooksUnknown(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	private := func(s *Settings) { s.Private, s.Seats = true, 2 }
	open, full, started := c.create(c.player("h1"), private), c.create(c.player("h2"), private), c.create(c.player("h3"), private)
	if err := c.join(c.player("guest"), full); err != nil {
		t.Fatal(err)
	}
	c.exec("UPDATE matches SET status = 'starting' WHERE id = $1", started.ID)
	if len(open.InviteCode) < 26 || open.InviteCode == full.InviteCode {
		t.Errorf("invite codes %q and %q", open.InviteCode, full.InviteCode)
	}

	stranger, busy := c.player("stranger"), c.player("busy")
	c.create(busy, nil)
	c.create(busy, nil)
	for _, user := range []store.UserID{stranger, busy} {
		_, unknown := c.Join(t.Context(), user, unknownMatch, "")
		for _, m := range []store.Match{open, full, started} {
			for _, code := range []string{"", "wrong", full.InviteCode[1:], strings.ToLower(m.InviteCode)} {
				_, err := c.Join(t.Context(), user, string(m.ID), code)
				if err == nil || err.Error() != unknown.Error() {
					t.Errorf("join with code %q: %v, want %v", code, err, unknown)
				}
			}
			_, err := c.Match(t.Context(), user, string(m.ID))
			wantErr(t, "looking", err, store.ErrNotFound)
		}
	}
	wantErr(t, "full with a code", c.join(stranger, full), ErrMatchFull)
	wantErr(t, "started with a code", c.join(stranger, started), ErrMatchClosed)
	if err := c.join(stranger, open); err != nil {
		t.Errorf("join with the code: %v", err)
	}
	if _, err := c.Match(t.Context(), stranger, string(open.ID)); err != nil {
		t.Errorf("looking after joining: %v", err)
	}
}

func TestJoinByCode(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, guest, late := c.player("host"), c.player("guest"), c.player("late")
	c.create(host, nil) // A public match has no code, so an empty one must not find it.
	m := c.create(host, func(s *Settings) { s.Private, s.Seats = true, 2 })
	for _, code := range []string{"", "wrong", m.InviteCode[1:], strings.ToLower(m.InviteCode), strings.Repeat("A", 26), m.InviteCode + "\x00"} {
		_, err := c.JoinByCode(t.Context(), guest, code)
		wantErr(t, fmt.Sprintf("code %q", code), err, store.ErrNotFound)
	}
	joined, err := c.JoinByCode(t.Context(), guest, m.InviteCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, member := joined.SeatOf(guest); !member || joined.ID != m.ID {
		t.Errorf("joined = %+v", joined)
	}
	// The rules are those of Join.
	_, err = c.JoinByCode(t.Context(), late, m.InviteCode)
	wantErr(t, "full", err, ErrMatchFull)
}

func TestMatchAndList(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, viewer := c.player("host"), c.player("viewer")
	c.grant(host, billing.InfiniteMatch)
	first, second := c.create(host, nil), c.create(host, nil)
	secret := c.create(host, func(s *Settings) { s.Private = true })
	full := c.create(host, func(s *Settings) { s.Seats, s.Bots = 2, []string{"easy"} })
	running := c.create(host, nil)
	c.exec("UPDATE matches SET status = 'running' WHERE id = $1", running.ID)
	cancelled := c.create(host, nil)
	c.exec("UPDATE matches SET status = 'cancelled' WHERE id = $1", cancelled.ID)

	check := func(what string, user store.UserID, wantOpen, wantMine []store.Match) {
		t.Helper()
		open, mine, _, err := c.List(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range []struct {
			name      string
			got, want []store.Match
		}{{"open", open, wantOpen}, {"mine", mine, wantMine}} {
			same := func(a, b store.Match) bool { return a.ID == b.ID && len(a.Seats) == len(b.Seats) }
			if !slices.EqualFunc(l.got, l.want, same) {
				t.Errorf("%s: %s matches = %+v, want %+v", what, l.name, l.got, l.want)
			}
		}
	}
	check("viewer", viewer, []store.Match{second, first}, nil)
	check("host", host, nil, []store.Match{running, full, secret, second, first})
	if err := c.join(viewer, first); err != nil {
		t.Fatal(err)
	}
	check("viewer after joining", viewer, []store.Match{second}, []store.Match{c.reload(first)})

	for _, tt := range []struct {
		name string
		user store.UserID
		id   string
		want error
	}{
		{"public", viewer, string(second.ID), nil},
		{"full", viewer, string(full.ID), nil},
		{"own private", host, string(secret.ID), nil},
		{"own running", host, string(running.ID), nil},
		{"someone's running", viewer, string(running.ID), store.ErrNotFound},
		{"unknown", viewer, unknownMatch, store.ErrNotFound},
		{"nonsense", viewer, "nonsense", store.ErrNotFound},
	} {
		got, err := c.Match(t.Context(), tt.user, tt.id)
		wantErr(t, tt.name, err, tt.want)
		if err == nil && string(got.ID) != tt.id {
			t.Errorf("%s: got match %s", tt.name, got.ID)
		}
	}
}

func TestSimultaneousJoinsFillExactlyTheFreeSeats(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	m := c.create(c.player("host"), nil)
	guests := c.players("guest", 20)

	got := race(t, len(guests), func(i int) error { return c.join(guests[i], m) })
	if got[nil] != 15 || got[ErrMatchFull] != 5 {
		t.Errorf("results = %v, want 15 joins and 5 refusals", got)
	}
	for i, seat := range c.reload(m).Seats {
		if seat.No != i+1 {
			t.Errorf("seat %d has number %d", i+1, seat.No)
		}
	}
	if n := len(c.reload(m).Seats); n != 16 {
		t.Errorf("%d seats taken, want 16", n)
	}
}

func TestSimultaneousJoinsRespectTheActiveMatchLimit(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	var matches []store.Match
	for _, host := range c.players("host", 10) {
		matches = append(matches, c.create(host, nil))
	}
	user := c.player("eager")
	// Half of the requests join and half create.
	got := race(t, 2*len(matches), func(i int) error {
		if i%2 == 0 {
			return c.join(user, matches[i/2])
		}
		_, err := c.Create(t.Context(), user, Settings{Name: "One more", DurationDays: 7, Seats: 2})
		return err
	})
	if got[nil] != 2 || got[ErrTooManyMatches] != 18 {
		t.Errorf("results = %v, want 2 successes and 18 refusals", got)
	}
	if _, mine, _, err := c.List(t.Context(), user); err != nil || len(mine) != 2 {
		t.Errorf("the player is in %d matches, %v; want 2", len(mine), err)
	}
}

// Sending one request many times takes one seat.
func TestSimultaneousJoinsByOnePlayer(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	m, user := c.create(c.player("host"), nil), c.player("eager")
	if got := race(t, 10, func(int) error { return c.join(user, m) }); got[nil] != 10 {
		t.Errorf("results = %v, want only successes", got)
	}
	if n := len(c.reload(m).Seats); n != 2 {
		t.Errorf("%d seats taken, want 2", n)
	}
}

// brokenBilling fails for one key and denies the rest.
type brokenBilling struct{ key billing.Key }

var errBroken = errors.New("billing is down")

func (b brokenBilling) Has(_ context.Context, _ store.UserID, key billing.Key, _ time.Time) (bool, error) {
	if key == b.key {
		return false, errBroken
	}
	return false, nil
}

func TestFailuresAreReported(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host := c.player("host")
	m := c.create(host, nil)
	settings := Settings{Name: "A test match", DurationDays: 7, Seats: 2}

	c.entitlements = brokenBilling{billing.NationPick}
	_, err := c.Create(t.Context(), host, settings)
	wantErr(t, "create without billing", err, errBroken)
	wantErr(t, "join without billing", c.join(host, m), errBroken)
	c.entitlements = brokenBilling{billing.InfiniteMatch}
	_, err = c.Create(t.Context(), host, Settings{Name: "A test match", Seats: 2})
	wantErr(t, "infinite match without billing", err, errBroken)

	c.entitlements = brokenBilling{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = c.Create(ctx, host, settings)
	wantErr(t, "create", err, context.Canceled)
	_, err = c.Join(ctx, host, string(m.ID), "")
	wantErr(t, "join", err, context.Canceled)
	_, err = c.JoinByCode(ctx, host, strings.Repeat("A", 26))
	wantErr(t, "join by code", err, context.Canceled)
	_, err = c.Match(ctx, host, string(m.ID))
	wantErr(t, "match", err, context.Canceled)
	_, _, _, err = c.List(ctx, host)
	wantErr(t, "list", err, context.Canceled)
	_, _, err = c.Results(ctx, host, string(m.ID))
	wantErr(t, "results", err, context.Canceled)
}

func TestLeave(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	alice, bob, eve := c.player("alice"), c.player("bob"), c.player("eve")
	c.grant(bob, billing.NationPick)
	settings := Settings{Name: "Test match", DurationDays: 7, Seats: 3}
	m, err := c.Create(t.Context(), alice, settings)
	if err != nil {
		t.Fatal(err)
	}
	id := string(m.ID)
	if _, err := c.Join(t.Context(), bob, id, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PickNation(t.Context(), bob, id, "nation_03"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		user store.UserID
		id   string
	}{{eve, id}, {bob, unknownMatch}, {bob, "nonsense"}} {
		if err := c.Leave(t.Context(), tt.user, tt.id); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Leave(%s) = %v, want ErrNotFound", tt.id, err)
		}
	}

	// A guest frees the seat and the nation, and may come back.
	if err := c.Leave(t.Context(), bob, id); err != nil {
		t.Fatal(err)
	}
	m, err = c.Match(t.Context(), alice, id)
	if err != nil || m.Status != store.StatusLobby || len(m.Seats) != 1 || m.Seats[0].User != alice {
		t.Errorf("after the guest left: %+v, %v", m, err)
	}
	c.grant(eve, billing.NationPick)
	if _, err := c.Join(t.Context(), eve, id, ""); err != nil {
		t.Error(err)
	}
	if _, err := c.PickNation(t.Context(), eve, id, "nation_03"); err != nil {
		t.Errorf("the nation is still taken: %v", err)
	}
	if _, err := c.Join(t.Context(), bob, id, ""); err != nil {
		t.Error(err)
	}

	// The host takes the match along, for the guests too.
	if err := c.Leave(t.Context(), alice, id); err != nil {
		t.Fatal(err)
	}
	for _, user := range []store.UserID{alice, bob, eve} {
		if _, mine, _, err := c.List(t.Context(), user); err != nil || len(mine) != 0 {
			t.Errorf("active matches = %+v, %v, want none", mine, err)
		}
	}
	if err := c.Leave(t.Context(), bob, id); !errors.Is(err, ErrMatchClosed) {
		t.Errorf("leaving a cancelled match = %v, want ErrMatchClosed", err)
	}
	if _, err := c.Join(t.Context(), c.player("late"), id, ""); !errors.Is(err, ErrMatchClosed) {
		t.Errorf("joining a cancelled match = %v, want ErrMatchClosed", err)
	}

	// Abandoned lobbies no longer block a player at the limit.
	for range freeMatches + 1 {
		m, err := c.Create(t.Context(), alice, settings)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Leave(t.Context(), alice, string(m.ID)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCannotLeaveAMatchThatIsStarting(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	alice := c.player("alice")
	m, err := c.Create(t.Context(), alice, Settings{Name: "Test match", DurationDays: 7, Seats: 2, Bots: []string{"easy"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Start(t.Context(), alice, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	if err := c.Leave(t.Context(), alice, string(m.ID)); !errors.Is(err, ErrMatchClosed) {
		t.Errorf("Leave = %v, want ErrMatchClosed", err)
	}
}

// Who has lost in a match cannot come back, whatever the match is doing, and may join another one instead.
func TestLosersStayOut(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, loser := c.player("host"), c.player("loser")
	m := c.create(host, func(s *Settings) { s.Private = true })
	if _, err := c.JoinByCode(t.Context(), loser, m.InviteCode); err != nil {
		t.Fatal(err)
	}
	second := c.create(loser, nil)
	third := c.create(host, nil)
	wantErr(t, "a third match", c.join(loser, third), ErrTooManyMatches)
	c.exec("UPDATE match_seats SET eliminated_tick = 70, elimination = 'resigned' WHERE user_id = $1 AND match_id = $2", loser, m.ID)
	for _, status := range []string{"running", "finished", "lobby"} { // The last one cannot happen, but it must not matter.
		c.exec("UPDATE matches SET status = $1 WHERE id = $2", status, m.ID)
		_, err := c.JoinByCode(t.Context(), loser, m.InviteCode)
		wantErr(t, status+": by code", err, ErrEliminated)
		_, err = c.Join(t.Context(), loser, string(m.ID), "")
		wantErr(t, status+": by ID", err, ErrEliminated)
		if err := c.Leave(t.Context(), loser, string(m.ID)); err == nil {
			t.Errorf("%s: the seat of a loser is free", status)
		}
		if seat, ok := c.reload(m).SeatOf(loser); !ok || seat.EliminatedTick != 70 {
			t.Errorf("%s: seat %+v, %t", status, seat, ok)
		}
	}
	if got, err := c.Match(t.Context(), loser, string(m.ID)); err != nil || got.ID != m.ID {
		t.Errorf("the loser cannot look at the match: %v", err)
	}
	if err := c.join(loser, third); err != nil { // The lost match does not count.
		t.Errorf("no place for another match: %v", err)
	}
	if _, mine, _, err := c.List(t.Context(), loser); err != nil || len(mine) != 2 || mine[0].ID != third.ID || mine[1].ID != second.ID {
		t.Errorf("mine = %+v, %v", mine, err)
	}
}

func TestNations(t *testing.T) {
	t.Parallel()
	l := New(nil, nil, Config{Nations: []string{"b", "a", "b"}, NationNames: map[string]string{"a": "Aland", "b": "Borneo"}})
	if got := l.Nations(); !slices.Equal(got, []Nation{{"a", "Aland"}, {"b", "Borneo"}}) {
		t.Errorf("Nations() = %v", got)
	}
}
