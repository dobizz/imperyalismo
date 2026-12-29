package lobby

import (
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// offers is a catalogue like the one in docs/runbooks/payments.md, for a provider that exists only in tests.
const offers = `{"products": [
	{"key": "premium", "title": "Premium", "price": {"minor": 699, "currency": "USD"}, "period": {"days": 30},
		"grants": [{"key": "nation_pick"}, {"key": "infinite_match"}], "providers": {"prepaid": ""}},
	{"key": "agent", "title": "Agent access", "price": {"minor": 299, "currency": "USD"}, "period": {"days": 30},
		"grants": [{"key": "mcp_access"}], "providers": {"prepaid": ""}},
	{"key": "flag", "title": "Flag", "price": {"minor": 99, "currency": "USD"},
		"grants": [{"key": "cosmetic", "item": "flag"}], "providers": {"prepaid": ""}}]}`

// shop sells the offers to the players of a club, at the time of the club.
type shop struct {
	*club
	sales *billing.Service
	bank  *billingtest.Prepaid
}

func newShop(t *testing.T) shop {
	t.Helper()
	s := shop{club: newClub(t), bank: billingtest.NewPrepaid()}
	catalogue, err := billing.ReadCatalogue(strings.NewReader(offers))
	if err != nil {
		t.Fatal(err)
	}
	s.sales, err = billing.NewService(billing.Config{
		Store: s.store, Catalogue: catalogue, Providers: []billing.Provider{s.bank}, PublicURL: "https://play.example",
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return s.now() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// buy pays for a product, or does nothing if there is none.
func (s shop) buy(user store.UserID, product string) {
	s.t.Helper()
	if product == "" {
		return
	}
	if _, err := s.sales.Start(s.t.Context(), user, s.bank.Name(), product); err != nil {
		s.t.Fatal(err)
	}
	var ref billing.Ref
	if err := s.pool.QueryRow(s.t.Context(), "SELECT provider_ref FROM checkouts WHERE user_id = $1", user).Scan(&ref.ID); err != nil {
		s.t.Fatal(err)
	}
	s.bank.Do(ref, billingtest.Pay, s.now())
	header, body := s.bank.Notification(ref, billingtest.Pay)
	if err := s.sales.Notify(s.t.Context(), s.bank.Name(), header, body); err != nil {
		s.t.Fatal(err)
	}
}

// finished makes a match that the player was in and that ended some time ago.
func (s shop) finished(user store.UserID, ago time.Duration) store.Match {
	s.t.Helper()
	m := s.create(user, nil)
	s.exec("UPDATE matches SET status = 'finished', ended_by = 'time', finished_tick = 9, finished_at = $2 WHERE id = $1", m.ID, s.now().Add(-ago))
	return m
}

// TestWhatIsSold has the rows of the table "What is sold" in docs/design/monetization.md, for a player who has paid for
// nothing, for premium, for the agent add-on and for a cosmetic item. The monthly item is not there yet.
func TestWhatIsSold(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	s.now = func() time.Time { return now }
	const day = 24 * time.Hour

	host := func(days int) func(store.UserID) error {
		return func(user store.UserID) error {
			_, err := s.Create(t.Context(), user, Settings{Name: "A test match", DurationDays: days, Seats: 2})
			return err
		}
	}
	// active joins so many matches and returns what the last one said.
	active := func(n int) func(store.UserID) error {
		return func(user store.UserID) error {
			for i := range n {
				if err := s.join(user, s.create(s.player(fmt.Sprint(user, i)), nil)); err != nil || i == n-1 {
					return err
				}
			}
			return nil
		}
	}
	results := func(ago time.Duration) func(store.UserID) error {
		return func(user store.UserID) error {
			m := s.finished(user, ago)
			_, _, err := s.Results(t.Context(), user, string(m.ID))
			_, _, finished, listErr := s.List(t.Context(), user)
			if listErr != nil {
				t.Error(listErr)
			}
			if listed := len(finished) == 1; listed != (err == nil) {
				t.Errorf("in the list: %v, but the results say %v", listed, err)
			}
			return err
		}
	}
	has := func(key billing.Key) func(store.UserID) error {
		return func(user store.UserID) error { return s.require(t.Context(), user, key) }
	}

	all := []string{"", "premium", "agent", "flag"}
	for _, row := range []struct {
		offer, what string
		do          func(store.UserID) error
		// may lists the products with which it works. The others give the refusal.
		may     []string
		refusal error
	}{
		{"7, 14 and 30 day matches", "7", host(7), all, nil},
		{"7, 14 and 30 day matches", "14", host(14), all, nil},
		{"7, 14 and 30 day matches", "30", host(30), all, nil},
		{"nation", "reserve one before the start", func(user store.UserID) error {
			_, err := s.PickNation(t.Context(), user, string(s.create(user, nil).ID), "nation_05")
			return err
		}, []string{"premium"}, ErrPremiumRequired},
		{"infinite match", "host", host(0), []string{"premium"}, ErrPremiumRequired},
		{"infinite match", "join", func(user store.UserID) error {
			m := s.create(s.player("host of "+string(user)), nil)
			s.exec("UPDATE matches SET duration_days = NULL, end_tick = NULL WHERE id = $1", m.ID)
			return s.join(user, m)
		}, all, nil},
		{"active matches at once", "2", active(2), all, nil},
		{"active matches at once", "3", active(3), []string{"premium"}, ErrTooManyMatches},
		{"active matches at once", "6", active(6), []string{"premium"}, ErrTooManyMatches},
		{"active matches at once", "7", active(7), nil, ErrTooManyMatches},
		{"match history", "ended just now", results(0), all, nil},
		{"match history", "ended almost 30 days ago", results(30*day - time.Microsecond), all, nil},
		{"match history", "ended 30 days ago", results(30 * day), []string{"premium"}, ErrPremiumRequired},
		{"match history", "ended a year ago", results(365 * day), []string{"premium"}, ErrPremiumRequired},
		{"MCP agent access", "connect", has(billing.MCPAccess), []string{"agent"}, ErrPremiumRequired},
		{"cosmetics", "sold singly", has(billing.Cosmetic), []string{"flag"}, ErrPremiumRequired},
	} {
		for _, product := range all {
			user := s.player(row.offer + row.what + product)
			s.buy(user, product)
			want := row.refusal
			if slices.Contains(row.may, product) {
				want = nil
			}
			wantErr(t, fmt.Sprintf("%s, %s, with %q", row.offer, row.what, product), row.do(user), want)
		}
	}
}

// The row "Full map, all nations, all rules": a match is made of the same things whoever hosts it. Only the seed and the
// nations that somebody reserved differ.
func TestPremiumPlaysTheSameGame(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	made := map[string]string{}
	for _, product := range []string{"", "premium"} {
		user := s.player("host " + product)
		s.buy(user, product)
		m := s.create(user, func(set *Settings) { set.Bots = slices.Repeat([]string{"easy"}, 15) })
		s.exec("UPDATE matches SET seed = $1", make([]byte, 32))
		started, err := s.Start(t.Context(), user, string(m.ID))
		if err != nil {
			t.Fatal(err)
		}
		var rules string
		if err := s.pool.QueryRow(t.Context(), `SELECT concat_ws(' ', ruleset_version, content_hash, duration_days, end_tick, max_seats)
			FROM matches WHERE id = $1`, m.ID).Scan(&rules); err != nil {
			t.Fatal(err)
		}
		for i := range started.Seats {
			started.Seats[i].User = ""
		}
		made[product] = fmt.Sprintf("%s %+v", rules, started.Seats)
	}
	if made[""] != made["premium"] {
		t.Errorf("a free host gets %s\nand a premium host %s", made[""], made["premium"])
	}
}

// The rows "Subscription ends mid-match", "Refund or dispute" and the first half of "Host of an infinite match stops
// paying": the match goes on as it is, and everything that is asked again is refused.
func TestLosingPremiumChangesNoMatch(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(shop, store.UserID){
		"ended": func(s shop, _ store.UserID) {
			late := time.Now().AddDate(0, 0, 31)
			s.now = func() time.Time { return late }
		},
		"refunded": func(s shop, user store.UserID) {
			s.exec("UPDATE entitlements SET revoked_at = now() - interval '1 minute' WHERE user_id = $1", user)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShop(t)
			user := s.player("host")
			s.buy(user, "premium")
			endless := s.create(user, func(set *Settings) { set.DurationDays, set.Bots = 0, []string{"easy"} })
			timed := s.create(user, func(set *Settings) { set.Bots = []string{"easy"} })
			waiting := s.create(user, func(set *Settings) { set.DurationDays, set.Bots = 0, []string{"easy"} })
			for _, m := range []store.Match{endless, timed, waiting} {
				if _, err := s.PickNation(t.Context(), user, string(m.ID), "nation_05"); err != nil {
					t.Fatal(err)
				}
			}
			for _, m := range []store.Match{endless, timed} {
				if _, err := s.Start(t.Context(), user, string(m.ID)); err != nil {
					t.Fatal(err)
				}
			}
			s.exec("UPDATE matches SET status = 'running' WHERE status = 'starting'")
			matches := []store.Match{s.reload(endless), s.reload(timed), s.reload(waiting)}

			lose(s, user)
			_, err := s.PickNation(t.Context(), user, string(waiting.ID), "nation_06")
			wantErr(t, "another nation", err, ErrPremiumRequired)
			_, err = s.Start(t.Context(), user, string(waiting.ID))
			wantErr(t, "starting an infinite match", err, ErrPremiumRequired)
			_, err = s.Create(t.Context(), user, Settings{Name: "One more", DurationDays: 7, Seats: 2})
			wantErr(t, "a fourth active match", err, ErrTooManyMatches)
			for _, before := range matches {
				after := s.reload(before)
				seat, member := after.SeatOf(user)
				if !reflect.DeepEqual(after, before) || !member || seat.Nation != "nation_05" || after.Host != user {
					t.Errorf("the match changed from %+v to %+v", before, after)
				}
			}
			if _, mine, _, err := s.List(t.Context(), user); err != nil || len(mine) != 3 {
				t.Errorf("%d active matches, %v; want all 3", len(mine), err)
			}
		})
	}
}
