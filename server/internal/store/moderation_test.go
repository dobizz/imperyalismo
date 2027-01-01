package store_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// moderator makes dora one. She has no seat in the match.
func (c *talking) moderator() store.UserID {
	c.Helper()
	if err := c.store.SetRole(c.Context(), c.dora, store.RoleModerator); err != nil {
		c.Fatal(err)
	}
	return c.dora
}

func (c *talking) sanction(user store.UserID, kind string, days int) {
	c.Helper()
	if err := c.store.IssueSanction(c.Context(), c.dora, user, store.NewSanction{Kind: kind, Reason: "x", Days: days}); err != nil {
		c.Fatal(err)
	}
}

// Every way into the game asks for an active account, and a suspension ends by itself.
func TestSuspensionAndBan(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.moderator()
	hash := []byte("session of bob")
	if err := c.store.CreateSession(t.Context(), c.bob, hash, "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	lobby := createMatch(t, c.store, newMatch(c.alice))
	enter := func() map[string]error {
		tickets := 0
		_, session := c.store.SessionUser(t.Context(), hash, time.Now())
		tickets++
		ticket := []byte{byte(tickets)}
		if err := c.store.IssueTicket(t.Context(), ticket, hash, c.match, time.Minute); err != nil {
			t.Fatal(err)
		}
		_, redeemed := c.store.RedeemTicket(t.Context(), ticket)
		_, created := c.store.CreateMatch(t.Context(), newMatch(c.bob), allowCreate)
		return map[string]error{
			"session": session, "ticket": redeemed, "create": created, "join": c.store.JoinMatch(t.Context(), lobby, c.bob, allowJoin),
			"leave": c.store.LeaveMatch(t.Context(), lobby, c.bob, func(store.Match) (bool, error) { return false, nil }),
		}
	}
	check := func(what string, want error) {
		t.Helper()
		for door, err := range enter() {
			if !errors.Is(err, want) {
				t.Errorf("%s: %s = %v, want %v", what, door, err, want)
			}
		}
	}
	check("before", nil)
	for _, kind := range []string{store.SanctionWarning, store.SanctionUnranked, store.SanctionChatMute} {
		c.sanction(c.bob, kind, 0)
	}
	check("with sanctions that bar nobody", nil)
	c.sanction(c.bob, store.SanctionSuspension, 3)
	check("suspended", store.ErrNotFound)
	c.exec("UPDATE sanctions SET starts_at = now() - interval '4 days', ends_at = now() - interval '1 second' WHERE kind = 'suspension'")
	check("after the suspension", nil)
	c.sanction(c.bob, store.SanctionBan, 0)
	check("banned", store.ErrNotFound)
	if u, err := c.store.User(t.Context(), c.bob); err != nil || u.Status != store.StatusBanned {
		t.Errorf("status %q, %v", u.Status, err)
	}
	// The nation stays with the account, so a caretaker looks after it and nobody is told.
	if m, err := c.store.Match(t.Context(), c.match); err != nil || m.Seats[1].User != c.bob || m.Seats[1].Controller != store.ControllerHuman {
		t.Errorf("seats %+v, %v", m.Seats, err)
	}
	c.exec("UPDATE sanctions SET lifted_at = now() WHERE kind = 'ban'")
	check("after the ban", nil)
}

func TestChatMuteOfAModerator(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.moderator()
	c.sanction(c.alice, store.SanctionChatMute, 1)
	for _, recipient := range []int{0, 2} {
		_, _, err := c.store.SaveChat(t.Context(), c.match, c.alice, recipient, "hello")
		wantErr(t, "muted", err, store.ErrMuted)
	}
	c.say(c.bob, 1, "she still gets this")
	c.want("alice", c.alice, nil, "2>1 she still gets this")
	c.exec("UPDATE sanctions SET starts_at = now() - interval '2 days', ends_at = now() - interval '1 second'")
	c.say(c.alice, 0, "again")
}

// A moderator who opens a case and joins the match in the same moment gets only one of the two.
func TestOpeningACaseAndJoiningAtOnce(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.moderator()
	for range 20 {
		id := createMatch(t, c.store, newMatch(c.alice))
		var wg sync.WaitGroup
		var opened, joined error
		wg.Go(func() { _, opened = c.store.Case(t.Context(), c.dora, c.alice) })
		wg.Go(func() { joined = c.store.JoinMatch(t.Context(), id, c.dora, allowJoin) })
		wait.Done(t, time.Minute, "the case and the join", wg.Wait)
		if (opened == nil) == (joined == nil) || opened != nil && !errors.Is(opened, store.ErrNotFound) || joined != nil && !errors.Is(joined, store.ErrInspected) {
			t.Fatalf("opening: %v, joining: %v", opened, joined)
		}
		c.exec("DELETE FROM matches WHERE id = $1", id)
		c.exec("DELETE FROM match_inspections")
	}
}

func TestModerationIsForModerators(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	_, err := c.store.OpenCases(t.Context(), c.dora)
	wantErr(t, "a player", err, store.ErrNotFound)
	c.moderator()
	c.exec("INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'ban', 'x')", c.dora)
	_, err = c.store.Case(t.Context(), c.dora, c.alice)
	wantErr(t, "a moderator who is banned", err, store.ErrNotFound)
	// The first moderator has no account that issued the ban, and the audit trail has nothing of what was refused.
	var events int
	if err := c.pool.QueryRow(t.Context(), "SELECT count(*) FROM audit_events WHERE action <> 'role.set'").Scan(&events); err != nil || events != 0 {
		t.Errorf("%d events, %v", events, err)
	}
	wantErr(t, "appeal without a sanction", c.store.Appeal(t.Context(), c.alice, string(unknownUser), "x"), store.ErrNotFound)
	c.exec("INSERT INTO sanctions (id, user_id, kind, reason, lifted_at) VALUES ($1, $2, 'warning', 'x', now())", unknownUser, c.alice)
	wantErr(t, "appeal too late", c.store.Appeal(t.Context(), c.alice, string(unknownUser), "x"), store.ErrNotInForce)
}

// Lifting a sanction settles the appeal against it, also by the moderator who issued it.
func TestLiftingGrantsTheAppeal(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.moderator()
	c.sanction(c.alice, store.SanctionBan, 0)
	own, err := c.store.SanctionsOf(t.Context(), c.alice)
	if err != nil || len(own) != 1 {
		t.Fatalf("%+v, %v", own, err)
	}
	if err := errors.Join(c.store.Appeal(t.Context(), c.alice, own[0].ID, "sorry"), c.store.LiftSanction(t.Context(), c.dora, c.alice, own[0].ID)); err != nil {
		t.Fatal(err)
	}
	if own, err = c.store.SanctionsOf(t.Context(), c.alice); err != nil || own[0].Appeal != "granted" || own[0].InForce || own[0].LiftedAt == nil {
		t.Errorf("%+v, %v", own, err)
	}
	wantErr(t, "another player's", c.store.LiftSanction(t.Context(), c.dora, c.bob, own[0].ID), store.ErrNotFound)
}

// A player who takes an ordinary word for a name and then deletes the account must not take the word out of what others wrote.
func TestDeletedNameLeavesTheTextsOfStrangers(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	eve := signIn(t, c.store, "eve")
	c.exec("UPDATE users SET display_name = 'cheat', email = 'eve@example.com' WHERE id = $1", eve.ID)
	const text = "a cheat, cheats, Cheat! EVE@example.com steve@example.com"
	c.exec("INSERT INTO player_reports (reporter_id, reported_id, reason, details) VALUES ($1, $2, 'other', $3)", c.alice, c.bob, text)
	c.exec("INSERT INTO player_reports (reporter_id, reported_id, reason, details) VALUES ($1, $2, 'cheating', $3)", eve.ID, c.dora, text)
	c.exec("INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'warning', $2)", c.bob, text)
	c.exec("INSERT INTO sanction_appeals (sanction_id, body) SELECT id, $1 FROM sanctions", text)
	texts := func() []string {
		t.Helper()
		var list []string
		if err := c.pool.QueryRow(t.Context(), `SELECT array[
			(SELECT details FROM player_reports WHERE reason = 'other'), (SELECT details FROM player_reports WHERE reason = 'cheating'),
			(SELECT reason FROM sanctions), (SELECT body FROM sanction_appeals)]`).Scan(&list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	if err := c.store.DeleteUser(t.Context(), eve.ID); err != nil {
		t.Fatal(err)
	}
	const (
		address = "a cheat, cheats, Cheat! [deleted] steve@example.com"
		both    = "a [deleted], cheats, [deleted]! [deleted] steve@example.com"
	)
	if got, want := texts(), []string{address, both, address, address}; !slices.Equal(got, want) {
		t.Errorf("after a stranger is gone: %q", got)
	}

	// Somebody who was in a match with bob.
	c.exec("UPDATE users SET display_name = 'cheat' WHERE id = $1", c.alice)
	if err := c.store.DeleteUser(t.Context(), c.alice); err != nil {
		t.Fatal(err)
	}
	if got, want := texts(), []string{both, both, both, both}; !slices.Equal(got, want) {
		t.Errorf("after a player of the match is gone: %q", got)
	}
}
