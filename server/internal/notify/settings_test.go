package notify

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestQuietHours(t *testing.T) {
	t.Parallel()
	const (
		night = "22:00-07:00"
		noons = "12:00-13:00"
	)
	for _, tt := range []struct {
		zone, hours, at string
		quiet           bool
		lasts           time.Duration
	}{
		{"UTC", night, "2027-01-12T21:59:59Z", false, 0},
		{"UTC", night, "2027-01-12T22:00:00Z", true, 9 * time.Hour},
		{"UTC", night, "2027-01-13T00:00:00Z", true, 7 * time.Hour},
		{"UTC", night, "2027-01-13T06:59:30Z", true, 30 * time.Second},
		{"UTC", night, "2027-01-13T07:00:00Z", false, 0},
		{"UTC", noons, "2027-01-12T11:59:59Z", false, 0},
		{"UTC", noons, "2027-01-12T12:00:00Z", true, time.Hour},
		{"UTC", noons, "2027-01-12T13:00:00Z", false, 0},
		// By the clock of the player, also at half an hour.
		{"Asia/Kolkata", night, "2027-01-12T16:29:59Z", false, 0},
		{"Asia/Kolkata", night, "2027-01-12T16:30:00Z", true, 9 * time.Hour},
		// On both sides of the line where the date changes.
		{"Pacific/Kiritimati", night, "2027-01-12T08:00:00Z", true, 9 * time.Hour},
		{"Pacific/Kiritimati", night, "2027-01-12T17:00:00Z", false, 0},
		{"Pacific/Pago_Pago", night, "2027-01-12T09:00:00Z", true, 9 * time.Hour},
		{"Pacific/Pago_Pago", night, "2027-01-12T18:00:00Z", false, 0},
		// Berlin loses an hour on 28 March 2027 at 2, so that night is short, and has one twice on 31 October.
		{"Europe/Berlin", night, "2027-03-27T21:00:00Z", true, 8 * time.Hour},
		{"Europe/Berlin", night, "2027-03-28T05:00:00Z", false, 0},
		{"Europe/Berlin", night, "2027-03-28T20:00:00Z", true, 9 * time.Hour},
		{"Europe/Berlin", night, "2027-10-30T20:00:00Z", true, 10 * time.Hour},
		{"Europe/Berlin", night, "2027-10-31T05:59:00Z", true, time.Minute},
		{"Europe/Berlin", night, "2027-10-31T06:00:00Z", false, 0},
		// Hours that the clock skips do not exist, and those that it has twice are quiet twice.
		{"Europe/Berlin", "02:00-03:00", "2027-03-28T00:59:59Z", false, 0},
		{"Europe/Berlin", "02:00-03:00", "2027-03-28T01:00:00Z", false, 0},
		{"Europe/Berlin", "01:30-02:30", "2027-03-28T00:30:00Z", true, 30 * time.Minute},
		{"Europe/Berlin", "02:00-03:00", "2027-10-31T00:00:00Z", true, 2 * time.Hour},
		{"Europe/Berlin", "02:00-03:00", "2027-10-31T01:30:00Z", true, 30 * time.Minute},
		// A zone that this server does not know.
		{"Mars/Olympus", night, "2027-01-12T12:00:00Z", true, 48 * time.Hour},
	} {
		from, _ := clockMinutes(tt.hours[:5])
		until, _ := clockMinutes(tt.hours[6:])
		at, err := time.Parse(time.RFC3339, tt.at)
		if err != nil {
			t.Fatal(err)
		}
		a := store.AlertSettings{TimeZone: tt.zone, Quiet: &store.QuietHours{From: from, Until: until}}
		if got, lasts := isQuiet(a, at), quietFor(a, at); got != tt.quiet || lasts != tt.lasts {
			t.Errorf("%s in %s at %s: quiet is %t for %v, want %t for %v", tt.hours, tt.zone, tt.at, got, lasts, tt.quiet, tt.lasts)
		}
	}
	if isQuiet(store.AlertSettings{TimeZone: "UTC"}, time.Now()) {
		t.Error("quiet without quiet hours")
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	good, err := check(store.AlertSettings{Email: []string{"siege", "war"}, TimeZone: "America/New_York", Quiet: &store.QuietHours{From: 1439, Until: 0}})
	if err != nil || !slices.Equal(good.Email, []string{"war", "siege"}) || good.Browser == nil {
		t.Errorf("check() = %+v, %v", good, err)
	}
	for name, bad := range map[string]store.AlertSettings{
		"unknown kind":     {Email: []string{"spy"}, TimeZone: "UTC"},
		"twice the same":   {Browser: []string{"war", "war"}, TimeZone: "UTC"},
		"no time zone":     {},
		"that of a server": {TimeZone: "Local"},
		"unknown zone":     {TimeZone: "Mars/Olympus"},
		"a path":           {TimeZone: "../../etc/passwd"},
		"always quiet":     {TimeZone: "UTC", Quiet: &store.QuietHours{From: 5, Until: 5}},
		"too late":         {TimeZone: "UTC", Quiet: &store.QuietHours{From: 5, Until: 1440}},
		"too early":        {TimeZone: "UTC", Quiet: &store.QuietHours{From: -1, Until: 5}},
	} {
		if _, err := check(bad); !errors.Is(err, errSettings) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
