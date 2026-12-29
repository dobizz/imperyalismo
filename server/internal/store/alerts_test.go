package store_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestAlertSettings(t *testing.T) {
	t.Parallel()
	p := newPlayed(t)
	fresh := signIn(t, p.store, "fresh").ID
	if a, err := p.store.AlertSettings(t.Context(), fresh); err != nil || !reflect.DeepEqual(a, store.AlertSettings{}) {
		t.Errorf("a new player has %+v, %v", a, err)
	}
	for _, want := range []store.AlertSettings{
		{Email: []string{"war", "siege"}, Browser: []string{"proposal"}, Quiet: &store.QuietHours{From: 1320, Until: 0}, TimeZone: "Europe/Berlin"},
		{Email: []string{}, Browser: []string{}, TimeZone: "UTC"},
	} {
		if err := p.store.SaveAlertSettings(t.Context(), fresh, want); err != nil {
			t.Fatal(err)
		}
		if got, err := p.store.AlertSettings(t.Context(), fresh); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("settings = %+v, %v, want %+v", got, err, want)
		}
	}
	for name, bad := range map[string]store.AlertSettings{
		"unknown kind": {Email: []string{"x"}, TimeZone: "UTC"}, "always quiet": {Quiet: &store.QuietHours{From: 1, Until: 1}, TimeZone: "UTC"},
		"too late": {Quiet: &store.QuietHours{From: 1, Until: 1440}, TimeZone: "UTC"},
	} {
		if err := p.store.SaveAlertSettings(t.Context(), fresh, bad); err == nil {
			t.Errorf("%s is stored", name)
		}
	}
	wantErr(t, "a wrong token", p.store.StopAlertEmails(t.Context(), ""), store.ErrNotFound)
}

func TestAlertSeatsAndClaims(t *testing.T) {
	t.Parallel()
	p := newPlayed(t)
	war, old := store.MatchID(p.matches["LAPULAPU's war"]), store.MatchID(p.matches["Old war"])
	pause := store.MatchID(p.matches["His pause"])
	after := func() map[store.UserID]int64 {
		t.Helper()
		seats, err := p.store.AlertSeats(t.Context(), []store.MatchID{war})
		if err != nil {
			t.Fatal(err)
		}
		ticks := map[store.UserID]int64{}
		for _, s := range seats {
			ticks[s.User] = s.After
		}
		return ticks
	}
	alice, bob := p.alice.ID, p.bob.ID
	if got := after(); got[alice] != 41 || got[bob] != 42 { // The last visits.
		t.Errorf("after %v", got)
	}
	p.exec(t, "UPDATE match_seats SET joined_tick = 60 WHERE seat_no = 2")
	at := time.Date(2027, 1, 12, 12, 0, 0, 0, time.UTC)
	claim := func(at time.Time, allowed bool) (seen []time.Time, ok bool) {
		t.Helper()
		e := store.AlertEmail{User: alice, At: at, Since: at.Add(-24 * time.Hour), Marks: map[store.MatchID]int64{war: 50, old: 9}}
		to, ok, err := p.store.ClaimAlertEmail(t.Context(), e, func(a store.AlertSettings, emailed []time.Time) bool {
			if a.TimeZone != "Asia/Manila" || len(a.Email) != 1 {
				t.Errorf("the settings are %+v", a)
			}
			seen = emailed
			return allowed
		})
		if err != nil || ok != (to.Address == "alice-subject@example.com") || ok != (len(to.StopToken) >= 26) {
			t.Fatalf("claimed %+v, %t, %v", to, ok, err)
		}
		return seen, ok
	}
	if _, ok := claim(at, false); ok || after()[alice] != 41 {
		t.Error("a refused claim leaves something")
	}
	if _, ok := claim(at, true); !ok || after()[alice] != 50 || after()[bob] != 60 {
		t.Errorf("claimed is %t, after %v", ok, after())
	}
	if seen, _ := claim(at.Add(23*time.Hour), true); len(seen) != 1 || !seen[0].Equal(at) {
		t.Errorf("the claim sees %v", seen)
	}
	if seen, _ := claim(at.Add(25*time.Hour), true); len(seen) != 2 {
		t.Errorf("the claim sees %v", seen)
	}
	if seen, _ := claim(at.Add(25*time.Hour), false); len(seen) != 2 { // The first was forgotten.
		t.Errorf("the claim sees %v", seen)
	}

	marks := func() (n int) {
		t.Helper()
		if err := p.pool.QueryRow(t.Context(), "SELECT count(*) FROM alert_marks WHERE user_id = $1", alice).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if marks() != 3 { // Of the running match, the paused one and the finished one.
		t.Errorf("%d marks", marks())
	}
	if err := p.store.TidyAlerts(t.Context(), at.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if seen, _ := claim(at.Add(25*time.Hour), false); marks() != 2 || len(seen) != 1 {
		t.Errorf("%d marks and %v are left", marks(), seen)
	}
	p.exec(t, "DELETE FROM match_seats WHERE match_id = $1 AND user_id = $2", pause, alice)
	if err := p.store.TidyAlerts(t.Context(), at); err != nil || marks() != 1 {
		t.Errorf("%d marks after leaving, %v", marks(), err)
	}
	// Turning on another kind begins anew, and saving the same does not.
	p.exec(t, "UPDATE matches SET current_tick = 70")
	settings := store.AlertSettings{Email: []string{"war"}, TimeZone: "UTC"}
	for _, tt := range []struct {
		kinds []string
		want  int64
	}{{[]string{"war"}, 50}, {[]string{"war", "siege"}, 70}} {
		settings.Email = tt.kinds
		if err := p.store.SaveAlertSettings(t.Context(), alice, settings); err != nil {
			t.Fatal(err)
		}
		if got := after()[alice]; got != tt.want {
			t.Errorf("%v: after %d, want %d", tt.kinds, got, tt.want)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := p.store.AlertSettings(ctx, alice)
	wantErr(t, "settings", err, context.Canceled)
	wantErr(t, "save", p.store.SaveAlertSettings(ctx, alice, settings), context.Canceled)
	wantErr(t, "stop", p.store.StopAlertEmails(ctx, "x"), context.Canceled)
	wantErr(t, "tidy", p.store.TidyAlerts(ctx, at), context.Canceled)
	_, err = p.store.AlertSeats(ctx, nil)
	wantErr(t, "seats", err, context.Canceled)
}
