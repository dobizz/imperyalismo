package lobby

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

func (c *club) pick(user store.UserID, m store.Match, nation string) error {
	_, err := c.PickNation(c.t.Context(), user, string(m.ID), nation)
	return err
}

func TestPickNation(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, rival, free, stranger := c.player("host"), c.player("rival"), c.player("free"), c.player("stranger")
	for _, user := range []store.UserID{host, rival, stranger} {
		c.grant(user, billing.NationPick)
	}
	m := c.create(host, nil)
	for _, user := range []store.UserID{rival, free} {
		if err := c.join(user, m); err != nil {
			t.Fatal(err)
		}
	}

	got, err := c.PickNation(t.Context(), host, string(m.ID), "nation_05")
	if err != nil {
		t.Fatal(err)
	}
	if seat, _ := got.SeatOf(host); seat.Nation != "nation_05" || !seat.Picked {
		t.Errorf("seat = %+v", seat)
	}
	wantErr(t, "a nation that is taken", c.pick(rival, m, "nation_05"), ErrNationTaken)
	wantErr(t, "without the entitlement", c.pick(free, m, "nation_06"), ErrPremiumRequired)
	wantErr(t, "unknown nation", c.pick(host, m, "atlantis"), ErrUnknownNation)
	wantErr(t, "no nation", c.pick(host, m, ""), ErrUnknownNation)
	wantErr(t, "not in the match", c.pick(stranger, m, "nation_06"), store.ErrNotFound)
	for _, id := range []string{unknownMatch, "nonsense"} {
		_, err := c.PickNation(t.Context(), host, id, "nation_06")
		wantErr(t, "unknown match", err, store.ErrNotFound)
	}
	if err := c.pick(host, m, "nation_05"); err != nil {
		t.Errorf("picking the same nation again: %v", err)
	}
	if err := c.pick(host, m, "nation_06"); err != nil {
		t.Errorf("changing the pick: %v", err)
	}
	if err := c.pick(rival, m, "nation_05"); err != nil {
		t.Errorf("a nation that was given back: %v", err)
	}

	c.exec("UPDATE entitlements SET revoked_at = now() - interval '1 second' WHERE user_id = $1", host)
	wantErr(t, "after the entitlement was revoked", c.pick(host, m, "nation_07"), ErrPremiumRequired)
	if seat, _ := c.reload(m).SeatOf(host); seat.Nation != "nation_06" {
		t.Errorf("the reservation did not stay: %+v", seat)
	}
	c.exec("UPDATE matches SET status = 'starting'")
	wantErr(t, "after the start", c.pick(rival, m, "nation_08"), ErrMatchClosed)
}

func TestSimultaneousClaimsForOneNation(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	hosts, guests := c.players("host", 1), c.players("guest", 15)
	m := c.create(hosts[0], nil)
	for _, user := range guests {
		c.grant(user, billing.NationPick)
		if err := c.join(user, m); err != nil {
			t.Fatal(err)
		}
	}
	// A match has 16 seats, so 50 claims need several from each player. Every player asks for the
	// contested nation, and only the winner may repeat it with success.
	winners := make([]store.UserID, 50)
	got := race(t, len(winners), func(i int) error {
		user := guests[i%len(guests)]
		err := c.pick(user, m, "nation_01")
		if err == nil {
			winners[i] = user
		}
		return err
	})
	winners = slices.Compact(slices.Sorted(slices.Values(slices.DeleteFunc(winners, func(id store.UserID) bool { return id == "" }))))
	if len(winners) != 1 {
		t.Fatalf("winners = %v, want one", winners)
	}
	if got[nil]+got[ErrNationTaken] != 50 || got[nil] > 4 {
		t.Errorf("results = %v, want only the winner's 3 or 4 claims to succeed", got)
	}
	for _, seat := range c.reload(m).Seats {
		if (seat.Nation == "nation_01") != (seat.User == winners[0]) {
			t.Errorf("seat = %+v, but the winner is %s", seat, winners[0])
		}
	}
}

// Two players who swap nations at the same time must not make the database wait for ever.
func TestSimultaneousChangesOfNation(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	users := c.players("player", 4)
	m := c.create(users[0], nil)
	for _, user := range users {
		c.grant(user, billing.NationPick)
		if err := c.join(user, m); err != nil {
			t.Fatal(err)
		}
	}
	got := race(t, 40, func(i int) error {
		return c.pick(users[i%4], m, fmt.Sprintf("nation_%02d", 1+(i+i/4)%4))
	})
	if got[nil]+got[ErrNationTaken] != 40 {
		t.Errorf("results = %v, want only successes and taken nations", got)
	}
}

func TestStart(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, guest, stranger := c.player("host"), c.player("guest"), c.player("stranger")
	c.grant(guest, billing.NationPick)
	start := func(user store.UserID, m store.Match) error {
		_, err := c.Start(t.Context(), user, string(m.ID))
		return err
	}
	m := c.create(host, func(s *Settings) { s.Bots = []string{"easy", "hard", "easy"} })
	if err := c.join(guest, m); err != nil {
		t.Fatal(err)
	}
	if err := c.pick(guest, m, "nation_07"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "guest", start(guest, m), ErrNotHost)
	wantErr(t, "stranger", start(stranger, m), store.ErrNotFound)
	for _, id := range []string{unknownMatch, "nonsense"} {
		_, err := c.Start(t.Context(), host, id)
		wantErr(t, "unknown match", err, store.ErrNotFound)
	}
	if got := c.reload(m); got.Status != "lobby" {
		t.Fatalf("a refused start left the match %s", got.Status)
	}

	c.cfg.ContentHash, c.cfg.RulesetVersion = []byte("newer"), "2"
	started, err := c.Start(t.Context(), host, string(m.ID))
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "starting" || len(started.Seats) != 5 {
		t.Errorf("match = %+v", started)
	}
	nations := map[string]bool{}
	for _, seat := range started.Seats {
		if _, known := slices.BinarySearch(c.cfg.Nations, seat.Nation); !known || nations[seat.Nation] {
			t.Errorf("seat %d got %q", seat.No, seat.Nation)
		}
		nations[seat.Nation] = true
		if isGuest := seat.User == guest; seat.Picked != isGuest || (seat.Nation == "nation_07") != isGuest {
			t.Errorf("seat = %+v; only the guest reserved nation_07", seat)
		}
	}
	var hash, ruleset string
	if err := c.pool.QueryRow(t.Context(), "SELECT convert_from(content_hash, 'UTF8'), ruleset_version FROM matches").Scan(&hash, &ruleset); err != nil {
		t.Fatal(err)
	}
	if hash != "newer" || ruleset != "2" {
		t.Errorf("pinned to %q and rules %q, want those at the start", hash, ruleset)
	}
	wantErr(t, "starting twice", start(host, m), ErrMatchClosed)
	wantErr(t, "joining late", c.join(stranger, m), ErrMatchClosed)

	alone := c.create(host, nil)
	wantErr(t, "alone", start(host, alone), ErrTooFewPlayers)
	if err := c.join(guest, alone); err != nil {
		t.Fatal(err)
	}
	c.cfg.Nations = c.cfg.Nations[:1]
	wantErr(t, "game data lost its nations", start(host, alone), ErrTooFewNations)
}

// Nobody can slip in, or change nation, while a match starts.
func TestStartRacesWithJoinsAndPicks(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, picker := c.player("host"), c.player("picker")
	c.grant(picker, billing.NationPick)
	m := c.create(host, nil)
	if err := c.join(picker, m); err != nil {
		t.Fatal(err)
	}
	guests := c.players("guest", 10)
	got := race(t, 21, func(i int) error {
		switch {
		case i < 10:
			return c.join(guests[i], m)
		case i < 20:
			return c.pick(picker, m, c.cfg.Nations[i])
		}
		_, err := c.Start(t.Context(), host, string(m.ID))
		return err
	})
	if got[nil]+got[ErrMatchClosed] != 21 {
		t.Errorf("results = %v, want only successes and closed matches", got)
	}
	nations := map[string]bool{}
	for _, seat := range c.reload(m).Seats {
		if seat.Nation == "" || nations[seat.Nation] {
			t.Errorf("seat %d has nation %q, which is missing or a duplicate", seat.No, seat.Nation)
		}
		nations[seat.Nation] = true
	}
}

// testSeed returns seed number i of a fixed list, so the test always sees the same draws.
func testSeed(i int) []byte {
	sum := sha256.Sum256(binary.BigEndian.AppendUint64(nil, uint64(i))) //nolint:gosec // i is not negative.
	return sum[:]
}

func TestAssignSpreadsNationsEvenly(t *testing.T) {
	t.Parallel()
	const starts, reserved = 1000, "nation_09"
	nations := slices.Compact(slices.Sorted(slices.Values(fixtureNations(24))))
	seats := make([]store.Seat, 16)
	for i := range seats {
		seats[i].No = i + 1
	}
	// The reservation is in the last seat, so an assignment in seat order would break it.
	seats[15].Nation, seats[15].Picked = reserved, true

	perNation := map[string]int{}
	perSeat := map[int]map[string]int{}
	for i := range starts {
		got, err := assign(testSeed(i), nations, seats)
		if err != nil {
			t.Fatal(err)
		}
		if distinct := slices.Compact(slices.Sorted(maps.Values(got))); len(got) != 15 || len(distinct) != 15 {
			t.Fatalf("start %d gave %v, want 15 seats with different nations", i, got)
		}
		for no, nation := range got {
			perNation[nation]++
			if perSeat[no] == nil {
				perSeat[no] = map[string]int{}
			}
			perSeat[no][nation]++
		}
	}
	if perNation[reserved] != 0 || len(perNation) != 23 {
		t.Errorf("counts = %v, want 23 nations without the reserved one", perNation)
	}
	// Each nation is expected in 15/23 of the starts, 652 times with a standard deviation of 15.
	for nation, n := range perNation {
		if n < 592 || n > 712 {
			t.Errorf("%s was given %d times, want 652 ± 60", nation, n)
		}
	}
	// No seat may favour a nation. Chi-square with 22 degrees of freedom exceeds 60 once in
	// 40,000 tries.
	for no, counts := range perSeat {
		const expected = starts / 23.0
		chi := 0.0
		for _, nation := range nations {
			if nation != reserved {
				d := float64(counts[nation]) - expected
				chi += d * d / expected
			}
		}
		if chi > 60 {
			t.Errorf("seat %d: chi-square = %.1f, counts %v", no, chi, counts)
		}
	}
}

func TestAssign(t *testing.T) {
	t.Parallel()
	nations := []string{"a", "b", "c"}
	seats := []store.Seat{{No: 1}, {No: 2, Nation: "gone", Picked: true}, {No: 3, Nation: "b", Picked: true}}
	first, err := assign(testSeed(1), nations, seats)
	if err != nil || len(first) != 2 || first[1] == "" || first[2] == "" || first[1] == first[2] || first[1] == "b" || first[2] == "b" {
		t.Errorf("assign() = %v, %v; want a and c for seats 1 and 2", first, err)
	}
	if again, _ := assign(testSeed(1), nations, seats); !maps.Equal(first, again) {
		t.Errorf("the same seed gave %v, then %v", first, again)
	}
	if !slices.Equal(nations, []string{"a", "b", "c"}) {
		t.Errorf("assign changed its input to %v", nations)
	}
	_, err = assign(testSeed(1), nations[:2], seats)
	wantErr(t, "too few nations", err, ErrTooFewNations)
	_, err = assign(nil, nations, seats)
	wantErr(t, "no seed", err, kernel.ErrSeedTooShort)
}

func TestNationFailuresAreReported(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host := c.player("host")
	c.grant(host, billing.NationPick)
	m := c.create(host, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.Start(ctx, host, string(m.ID))
	wantErr(t, "start", err, context.Canceled)
	_, err = c.PickNation(ctx, host, string(m.ID), "nation_01")
	wantErr(t, "pick", err, context.Canceled)
}
