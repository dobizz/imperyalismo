package store_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const agent = "imperyalismo-agent"

var (
	reads = []string{"game:read"}
	plays = []string{"game:read", "game:economy"}
)

func (c *talking) grant(user store.UserID, client string, scopes []string, lasts time.Duration) error {
	return c.store.GrantAgent(c.Context(), store.NewAgentGrant{User: user, Match: c.match, Client: client, Scopes: scopes, Lasts: lasts})
}

func (c *talking) mustGrant(user store.UserID, client string) {
	c.Helper()
	if err := c.grant(user, client, reads, 0); err != nil {
		c.Fatal(err)
	}
}

// grantOf returns the ID of the player's grant for a client that is not revoked.
func (c *talking) grantOf(user store.UserID, client string) string {
	c.Helper()
	var id string
	if err := c.pool.QueryRow(c.Context(), "SELECT id::text FROM agent_grants WHERE user_id = $1 AND client_id = $2 AND revoked_at IS NULL", user, client).Scan(&id); err != nil {
		c.Fatal(err)
	}
	return id
}

// may checks whether the agent of alice may play now.
func (c *talking) may(when string, want bool) {
	c.Helper()
	seat, err := c.store.AgentSeat(c.Context(), c.alice, string(c.match), agent)
	// The list has the match if and only if the agent may play in it.
	places, listErr := c.store.AgentPlaces(c.Context(), c.alice, agent)
	if listErr != nil || len(places) > 1 || (len(places) == 1) != want || want && !reflect.DeepEqual(places[0].AgentSeat, seat) {
		c.Errorf("%s: the agent plays in %+v, %v", when, places, listErr)
	}
	if want {
		if err != nil || seat.No != 1 || seat.Match != c.match || len(seat.Scopes) == 0 {
			c.Errorf("%s: %+v, %v", when, seat, err)
		}
		return
	}
	wantErr(c.T, when, err, store.ErrNotFound)
}

func (c *talking) labelled(when string, want ...int) {
	c.Helper()
	if got, err := c.store.SeatsWithAgents(c.Context(), c.match); err != nil || !slices.Equal(got, want) {
		c.Errorf("%s: seats %v have an agent, %v, want %v", when, got, err, want)
	}
}

// history returns what happened to the grants of a player, the oldest first.
func (c *talking) history(user store.UserID) string {
	c.Helper()
	matches, err := c.store.AgentMatches(c.Context(), user)
	if err != nil {
		c.Fatal(err)
	}
	var all []string
	for _, m := range matches {
		for _, e := range slices.Backward(m.Events) {
			all = append(all, fmt.Sprint(e.Action, " ", len(e.Scopes)))
		}
	}
	return strings.Join(all, ", ")
}

func TestAgentGrant(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.may("without a grant", false)
	c.labelled("without a grant")
	c.mustGrant(c.alice, agent)
	c.may("with a grant", true)
	c.labelled("with a grant", 1)
	id := c.grantOf(c.alice, agent)

	for what, ask := range map[string]struct {
		user          store.UserID
		match, client string
	}{
		"another player":         {c.bob, string(c.match), agent},
		"another client":         {c.alice, string(c.match), "https://agent.example"},
		"no client":              {c.alice, string(c.match), ""},
		"another match":          {c.alice, string(createMatch(t, c.store, newMatch(c.alice))), agent},
		"no such match":          {c.alice, string(unknownUser), agent},
		"no UUID":                {c.alice, "' OR true --", agent},
		"a zero byte":            {c.alice, "\x00", agent},
		"nothing":                {c.alice, "", agent},
		"the match in capitals":  {c.alice, strings.ToUpper(string(c.match)), agent},
		"a player without seats": {c.dora, string(c.match), agent},
	} {
		_, err := c.store.AgentSeat(t.Context(), ask.user, ask.match, ask.client)
		wantErr(t, what, err, store.ErrNotFound)
	}
	for what, ask := range map[string]struct {
		user   store.UserID
		client string
	}{"another player": {c.bob, agent}, "another client": {c.alice, "https://agent.example"}, "no client": {c.alice, ""}} {
		if places, err := c.store.AgentPlaces(t.Context(), ask.user, ask.client); err != nil || len(places) > 0 {
			t.Errorf("%s plays in %+v, %v", what, places, err)
		}
	}

	// Each of these twice, because a request can be sent twice.
	for range 2 {
		c.mustGrant(c.alice, agent)
		c.may("granted again", true)
	}
	for range 2 {
		if err := c.store.PauseAgent(t.Context(), c.alice, id); err != nil {
			t.Fatal(err)
		}
		c.may("paused", false)
		c.labelled("paused", 1)
	}
	if err := c.grant(c.alice, agent, plays, 0); err != nil {
		t.Fatal(err)
	}
	c.may("changed during the pause", false)
	for range 2 {
		if err := c.store.ResumeAgent(t.Context(), c.alice, id); err != nil {
			t.Fatal(err)
		}
		c.may("resumed", true)
	}
	if seat, err := c.store.AgentSeat(t.Context(), c.alice, string(c.match), agent); err != nil || !slices.Equal(seat.Scopes, plays) || seat.Grant != id || seat.EndsAt != nil {
		t.Errorf("%+v, %v", seat, err)
	}
	for what, change := range map[string]func(context.Context, store.UserID, string) error{
		"pause": c.store.PauseAgent, "resume": c.store.ResumeAgent, "revoke": c.store.RevokeAgent,
	} {
		wantErr(t, what+" that of somebody else", change(t.Context(), c.bob, id), store.ErrNotFound)
		wantErr(t, what+" what does not exist", change(t.Context(), c.alice, string(unknownUser)), store.ErrNotFound)
		wantErr(t, what+" no UUID", change(t.Context(), c.alice, "x"), store.ErrNotFound)
	}
	c.may("after others tried", true)
	for range 2 {
		if err := c.store.RevokeAgent(t.Context(), c.alice, id); err != nil {
			t.Fatal(err)
		}
		c.may("revoked", false)
		c.labelled("revoked")
	}
	wantErr(t, "resume what is revoked", c.store.ResumeAgent(t.Context(), c.alice, id), store.ErrNotFound)
	wantErr(t, "pause what is revoked", c.store.PauseAgent(t.Context(), c.alice, id), store.ErrNotFound)
	if got, want := c.history(c.alice), "granted 1, paused 1, changed 2, resumed 2, revoked 2"; got != want {
		t.Errorf("history: %s, want %s", got, want)
	}
	c.mustGrant(c.alice, agent)
	c.may("granted anew", true)
	if c.grantOf(c.alice, agent) == id {
		t.Error("a revoked grant came back")
	}
	if got := c.history(c.bob); got != "" {
		t.Errorf("bob gets the history %s", got)
	}
}

func TestAgentGrantWithAnEnd(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	const day = 24 * time.Hour
	for range 2 { // The second one ends a moment later, which is no change.
		if err := c.grant(c.alice, agent, reads, day); err != nil {
			t.Fatal(err)
		}
	}
	seat, err := c.store.AgentSeat(t.Context(), c.alice, string(c.match), agent)
	if err != nil || seat.EndsAt == nil || time.Until(*seat.EndsAt) > day+time.Minute || time.Until(*seat.EndsAt) < day-time.Minute {
		t.Errorf("%+v, %v", seat, err)
	}
	c.exec("UPDATE agent_grants SET ends_at = now() - interval '1 millisecond'")
	c.may("after its end", false)
	c.labelled("after its end")
	if m, err := c.store.AgentMatches(t.Context(), c.alice); err != nil || len(m) != 1 || len(m[0].Grants) != 1 || !m[0].Grants[0].Over || m[0].Grants[0].Paused || !m[0].Open {
		t.Errorf("%+v, %v", m, err)
	}
	for _, lasts := range []time.Duration{7 * day, 0} {
		if err := c.grant(c.alice, agent, reads, lasts); err != nil {
			t.Fatal(err)
		}
		c.may("longer", true)
	}
	if got, want := c.history(c.alice), "granted 1, changed 1, changed 1"; got != want {
		t.Errorf("history: %s, want %s", got, want)
	}
}

// What happens to the seat, the match or the player ends a grant without anybody touching it, or removes it.
func TestWhatEndsAnAgentGrant(t *testing.T) {
	t.Parallel()
	lobby := "UPDATE matches SET status = 'lobby'"
	for what, x := range map[string]struct {
		before string
		end    func(c *talking) error
		// rows and events are how many are left.
		rows, events int
	}{
		"the nation lost": {"", func(c *talking) error {
			c.exec("UPDATE match_seats SET eliminated_tick = 5, elimination = 'resigned' WHERE seat_no = 1")
			return nil
		}, 1, 1},
		"the match is over": {"", func(c *talking) error {
			c.exec("UPDATE matches SET status = 'finished', finished_at = now()")
			return nil
		}, 1, 1},
		"left while it runs": {"", func(c *talking) error { return c.leave(c.alice) }, 1, 2},
		"left the lobby":     {lobby, func(c *talking) error { return c.leave(c.alice) }, 0, 0},
		"the match is cancelled": {lobby, func(c *talking) error {
			return c.store.LeaveMatch(c.Context(), c.match, c.alice, func(store.Match) (bool, error) { return true, nil })
		}, 0, 0},
		"the tutorial is ended": {
			"UPDATE matches SET is_private = true, invite_code = 'a code of a tutorial', is_tutorial = true",
			func(c *talking) error { return c.leave(c.alice) }, 1, 1,
		},
		"the account is deleted": {"", func(c *talking) error { return c.store.DeleteUser(c.Context(), c.alice) }, 0, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newTalking(t)
			if x.before != "" {
				c.exec(x.before)
			}
			c.mustGrant(c.alice, agent)
			c.may("before", true)
			c.labelled("before", 1)
			if err := x.end(c); err != nil {
				t.Fatal(err)
			}
			c.may(what, false)
			c.labelled(what)
			wantErr(t, "granting now", c.grant(c.alice, agent, reads, 0), store.ErrNotFound)
			if rows, events := count(t, c.pool, "agent_grants"), count(t, c.pool, "agent_grant_events"); rows != x.rows || events != x.events {
				t.Errorf("%d grants and %d events are left, want %d and %d", rows, events, x.rows, x.events)
			}
		})
	}
}

// A guest's grant goes with the match when its host cancels it, or deletes the account.
func TestAgentsOfACancelledMatch(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.exec("UPDATE matches SET status = 'lobby'")
	c.mustGrant(c.bob, agent)
	if err := c.store.DeleteUser(t.Context(), c.alice); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c.pool, "agent_grants"); n != 0 {
		t.Errorf("%d grants are left", n)
	}
}

// Whoever takes a seat over gets nothing of the agents of the player before.
func TestAgentsDoNotPassOnWithASeat(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.exec("UPDATE match_seats SET eliminated_tick = 1, elimination = 'military' WHERE seat_no = 4")
	c.mustGrant(c.bob, agent)
	c.labelled("before", 2)
	if err := c.leave(c.bob); err != nil {
		t.Fatal(err)
	}
	c.labelled("a bot has the seat")
	if err := c.joinLate(c.dora); err != nil {
		t.Fatal(err)
	}
	c.labelled("dora has the seat")
	for _, user := range []store.UserID{c.bob, c.dora} {
		_, err := c.store.AgentSeat(t.Context(), user, string(c.match), agent)
		wantErr(t, "agent of the seat", err, store.ErrNotFound)
	}
	if m, err := c.store.AgentMatches(t.Context(), c.bob); err != nil || len(m) != 1 || m[0].Open || len(m[0].Grants) != 0 || len(m[0].Events) != 2 {
		t.Errorf("bob sees %+v, %v", m, err)
	}
	if m, err := c.store.AgentMatches(t.Context(), c.dora); err != nil || len(m) != 1 || !m[0].Open || len(m[0].Events) != 0 {
		t.Errorf("dora sees %+v, %v", m, err)
	}
}

func TestLimitsOfAgentGrants(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.mustGrant(c.bob, agent) // That of another seat does not count.
	var all sync.WaitGroup
	results := make(chan error, 6)
	for i := range cap(results) {
		all.Go(func() { results <- c.grant(c.alice, fmt.Sprintf("agent %d", i/2), reads, 0) })
	}
	wait.Done(t, time.Minute, "the grants", all.Wait)
	close(results)
	refused := 0
	for err := range results {
		if err != nil {
			wantErr(t, "one too many", err, store.ErrTooManyAgents)
			refused++
		}
	}
	if n := count(t, c.pool, "agent_grants WHERE client_id <> 'imperyalismo-agent'"); n != store.MaxAgents || refused != 2 {
		t.Errorf("%d agents got a grant and %d requests were refused", n, refused)
	}
	c.labelled("two agents on one seat", 1, 2)

	id := c.grantOf(c.bob, agent)
	c.exec("INSERT INTO agent_grant_events (grant_id, action, scopes) SELECT $1, 'changed', '{game:read}' FROM generate_series(1, 98)", id)
	if err := c.store.PauseAgent(t.Context(), c.bob, id); err != nil {
		t.Fatal(err)
	}
	if err := c.store.ResumeAgent(t.Context(), c.bob, id); err != nil {
		t.Errorf("the last change of the day: %v", err)
	}
	if err := c.store.PauseAgent(t.Context(), c.bob, id); err != nil {
		t.Errorf("a pause is always possible: %v", err)
	}
	wantErr(t, "resuming too often", c.store.ResumeAgent(t.Context(), c.bob, id), store.ErrTooManyChanges)
	wantErr(t, "changing too often", c.grant(c.bob, agent, plays, 0), store.ErrTooManyChanges)
	wantErr(t, "granting too often", c.grant(c.bob, "other", reads, 0), store.ErrTooManyChanges)
	if err := c.store.RevokeAgent(t.Context(), c.bob, id); err != nil {
		t.Errorf("revoking is always possible: %v", err)
	}
	if err := c.grant(c.alice, "agent 9", reads, 0); err == nil {
		t.Error("the limit of agents is gone")
	}
	if m, err := c.store.AgentMatches(t.Context(), c.bob); err != nil || len(m) != 1 || len(m[0].Events) != 103 {
		t.Errorf("%d events, %v", len(m[0].Events), err)
	}
}

func TestAgentGrantsAreForPlayersInGoodStanding(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	wantErr(t, "a player without a seat", c.grant(c.dora, agent, reads, 0), store.ErrNotFound)
	c.mustGrant(c.alice, agent)
	c.exec("INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'suspension', 'test')", c.alice)
	wantErr(t, "a suspended player", c.grant(c.alice, "other", reads, 0), store.ErrNotFound)
	// Others must not learn of the sanction. The endpoint for agents refuses the player before it asks for a grant.
	c.labelled("while suspended", 1)

	for what, sql := range map[string]string{
		"no scope":      "INSERT INTO agent_grants (user_id, match_id, client_id, scopes) SELECT user_id, match_id, 'x', '{}' FROM agent_grants",
		"unknown scope": "INSERT INTO agent_grants (user_id, match_id, client_id, scopes) SELECT user_id, match_id, 'x', '{game:all}' FROM agent_grants",
		"no client":     "INSERT INTO agent_grants (user_id, match_id, client_id, scopes) SELECT user_id, match_id, '', scopes FROM agent_grants",
		"twice":         "INSERT INTO agent_grants (user_id, match_id, client_id, scopes) SELECT user_id, match_id, client_id, scopes FROM agent_grants",
	} {
		if _, err := c.pool.Exec(t.Context(), sql); err == nil {
			t.Errorf("the database takes a grant with %s", what)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.store.AgentSeat(ctx, c.alice, string(c.match), agent)
	wantErr(t, "cancelled", err, context.Canceled)
	_, err = c.store.SeatsWithAgents(ctx, c.match)
	wantErr(t, "cancelled", err, context.Canceled)
	_, err = c.store.AgentMatches(ctx, c.alice)
	wantErr(t, "cancelled", err, context.Canceled)
	wantErr(t, "cancelled", c.store.RevokeAgent(ctx, c.alice, "x"), context.Canceled)
}

// The list says what the player sees in the lobby, and comes in the same order every time.
func TestAgentPlaces(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.mustGrant(c.alice, agent)
	places, err := c.store.AgentPlaces(t.Context(), c.alice, agent)
	if err != nil || len(places) != 1 {
		t.Fatalf("%+v, %v", places, err)
	}
	m, err := c.store.Match(t.Context(), c.match)
	if err != nil {
		t.Fatal(err)
	}
	seat, _ := m.SeatOf(c.alice)
	if p := places[0]; p.Match != m.ID || p.Name != m.Name || p.Status != m.Status || p.Tutorial != m.Tutorial || p.Nation != seat.Nation || p.No != seat.No {
		t.Errorf("%+v, want what the lobby has: %+v", p, m)
	}
	first := c.match
	c.match = createMatch(t, c.store, newMatch(c.alice))
	c.mustGrant(c.alice, agent)
	want := []store.MatchID{first, c.match}
	slices.Sort(want)
	places, err = c.store.AgentPlaces(t.Context(), c.alice, agent)
	if err != nil || len(places) != 2 || places[0].Match != want[0] || places[1].Match != want[1] {
		t.Errorf("%+v, %v, want %v", places, err, want)
	}
}

// A command of an agent gets into the log only with a grant that counts at that moment, for that seat and what it does.
func TestCommandsOfAgents(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	leases := claim(t, c.store, "first")
	if len(leases) != 1 {
		t.Fatalf("leases = %+v", leases)
	}
	var sequence int64
	give := func(when string, want bool, seat int, right *store.AgentRight) {
		t.Helper()
		sequence++
		of := command(sequence, 10*sequence, seat, byte(sequence)) //nolint:gosec // Few.
		of.Source, of.Agent = store.SourceMCP, right
		browser := command(sequence+100, 10*sequence, 1, byte(sequence+100)) //nolint:gosec // In the same write, and never in the way.
		saved, err := c.store.SaveCommands(t.Context(), leases[0], []store.Command{of, browser})
		if err != nil || slices.Contains(saved, sequence) != want || !slices.Contains(saved, sequence+100) {
			t.Errorf("%s: saved %v, %v, want %v", when, saved, err, want)
		}
		logged, err := c.store.CommandWithID(t.Context(), c.match, seat, of.ID)
		if !want {
			wantErr(t, when, err, store.ErrNotFound)
			return
		}
		of.Agent = nil
		if err != nil || !reflect.DeepEqual(logged, of) {
			t.Errorf("%s: the log has %+v, %v, want %+v", when, logged, err, of)
		}
	}
	if err := c.grant(c.alice, agent, plays, 0); err != nil {
		t.Fatal(err)
	}
	c.mustGrant(c.bob, agent)
	id := c.grantOf(c.alice, agent)
	economy := &store.AgentRight{Grant: id, Scopes: []string{"game:economy"}}
	change := func(f func(context.Context, store.UserID, string) error) {
		t.Helper()
		if err := f(t.Context(), c.alice, id); err != nil {
			t.Fatal(err)
		}
	}
	give("with a grant", true, 1, economy)
	give("the seat of another player", false, 2, economy)
	give("a scope that was not granted", false, 1, &store.AgentRight{Grant: id, Scopes: []string{"game:economy", "game:military"}})
	give("a grant that is only for reading", false, 2, &store.AgentRight{Grant: c.grantOf(c.bob, agent), Scopes: []string{"game:economy"}})
	give("no such grant", false, 1, &store.AgentRight{Grant: string(unknownUser), Scopes: []string{"game:economy"}})
	change(c.store.PauseAgent)
	give("paused", false, 1, economy)
	change(c.store.ResumeAgent)
	give("resumed", true, 1, economy)

	// A write that failed is repeated without asking again, because the command may be in the log.
	again := command(sequence, 1000, 1, byte(sequence)) //nolint:gosec // Few.
	again.Source = store.SourceMCP
	change(c.store.RevokeAgent)
	if saved, err := c.store.SaveCommands(t.Context(), leases[0], []store.Command{again}); err != nil || len(saved) != 1 {
		t.Errorf("repeated after the grant was revoked: %v, %v", saved, err)
	}
	give("revoked", false, 1, economy)

	ticks, err := c.store.LastAgentCommands(t.Context(), c.match)
	if err != nil || !reflect.DeepEqual(ticks, map[int]int64{1: 1000}) {
		t.Errorf("LastAgentCommands() = %v, %v", ticks, err)
	}
	if ticks, err := c.store.LastAgentCommands(t.Context(), store.MatchID(unknownUser)); err != nil || len(ticks) > 0 {
		t.Errorf("LastAgentCommands() of no match = %v, %v", ticks, err)
	}
	if _, err := c.store.CommandWithID(t.Context(), c.match, 2, again.ID); err == nil {
		t.Error("another seat has the command too")
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.store.CommandWithID(ended, c.match, 1, again.ID); err == nil {
		t.Error("CommandWithID() without a database")
	}
	if _, err := c.store.LastAgentCommands(ended, c.match); err == nil {
		t.Error("LastAgentCommands() without a database")
	}
}
