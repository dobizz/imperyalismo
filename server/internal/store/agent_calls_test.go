package store_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

var callsAt = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

func (c *asking) save(calls ...store.AgentCall) {
	c.Helper()
	if err := c.store.SaveAgentCalls(c.Context(), calls); err != nil {
		c.Fatal(err)
	}
}

// log returns the entries that a player gets, each as a short text.
func (c *asking) log(user store.UserID, f store.CallFilter) (lines []string, page []store.LoggedCall, more bool) {
	c.Helper()
	page, more, err := c.store.AgentCalls(c.Context(), user, string(c.match), f)
	if err != nil {
		c.Fatal(err)
	}
	for _, x := range page {
		lines = append(lines, fmt.Sprintf("%s %s %s %d %s %s", x.Client, x.Tool, x.Outcome, x.Calls, x.Last.UTC().Format("15:04"), x.Arguments))
	}
	return lines, page, more
}

func TestAgentCalls(t *testing.T) {
	t.Parallel()
	c := newAsking(t)
	order := store.AgentCall{
		Grant: c.right.Grant, Tool: "declare_war", Outcome: "accepted", Arguments: json.RawMessage(`{"nation": "france"}`),
		Command: (store.CommandID{7}).String(), Calls: 1, First: callsAt, Last: callsAt,
	}
	read := func(outcome string, calls int, minute time.Duration) store.AgentCall {
		at := callsAt.Add(minute * time.Minute)
		return store.AgentCall{Grant: c.right.Grant, Tool: "list_units", Outcome: outcome, Calls: calls, Counted: true, First: at, Last: at}
	}
	gone := order
	gone.Grant = "00000000-0000-4000-8000-000000000000"
	c.save(order, gone, read("answered", 3, 1), read("limited_reads", 2, 2))
	c.save(read("answered", 4, 30), read("answered", 1, 57), order) // The second is in the next hour. An order is never counted.
	c.save()
	want := func(when string, user store.UserID, f store.CallFilter, all ...string) {
		t.Helper()
		if got, _, _ := c.log(user, f); !slices.Equal(got, all) {
			t.Errorf("%s: %q, want %q", when, got, all)
		}
	}
	war := agent + ` declare_war accepted 1 03:04 {"nation": "france"}`
	first, second, limited := agent+" list_units answered 7 03:34 {}", agent+" list_units answered 1 04:01 {}", agent+" list_units limited_reads 2 03:06 {}"
	want("everything", c.alice, store.CallFilter{}, second, first, limited, war, war)
	want("the agent", c.alice, store.CallFilter{Client: agent}, second, first, limited, war, war)
	want("another agent", c.alice, store.CallFilter{Client: "other"})
	want("what was refused", c.alice, store.CallFilter{Only: "refused"}, limited)
	want("orders", c.alice, store.CallFilter{Only: "orders"}, war, war)
	want("a strange name", c.alice, store.CallFilter{Client: "\x00"})
	_, page, _ := c.log(c.alice, store.CallFilter{})
	want("before", c.alice, store.CallFilter{Before: page[1].ID}, limited, war, war)
	want("before nothing", c.alice, store.CallFilter{Before: (store.CommandID{9}).String()})
	// Nobody else reads it, whatever they ask for.
	for _, user := range []store.UserID{c.bob, c.dora} {
		want("another player", user, store.CallFilter{})
		want("another player with an ID", user, store.CallFilter{Before: page[0].ID})
	}
	// It stays when the agent is revoked, and goes with the account.
	if err := c.store.RevokeAgent(t.Context(), c.alice, c.right.Grant); err != nil {
		t.Fatal(err)
	}
	want("revoked", c.alice, store.CallFilter{Only: "refused"}, limited)
	if err := c.store.DeleteUser(t.Context(), c.alice); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c.pool, "agent_calls"); n != 0 {
		t.Errorf("%d calls of a deleted account", n)
	}
}

func TestPagesOfAgentCalls(t *testing.T) {
	t.Parallel()
	c := newAsking(t)
	var all []store.AgentCall
	for i := range 120 {
		at := callsAt.Add(time.Duration(i/3) * time.Second) // Some at the same time.
		all = append(all, store.AgentCall{Grant: c.right.Grant, Tool: fmt.Sprint(i), Outcome: "accepted", Calls: 1, First: at, Last: at})
	}
	c.save(all...)
	seen, f := map[string]bool{}, store.CallFilter{}
	for pages := 1; ; pages++ {
		_, page, more := c.log(c.alice, f)
		for _, x := range page {
			seen[x.Tool] = true
		}
		if !more {
			if pages != 3 || len(page) != 20 {
				t.Errorf("%d pages, and %d entries on the last one", pages, len(page))
			}
			break
		}
		f.Before = page[len(page)-1].ID
	}
	if len(seen) != 120 {
		t.Errorf("%d of 120 entries are on the pages", len(seen))
	}
}

func TestPruneAgentCalls(t *testing.T) {
	t.Parallel()
	c := newAsking(t)
	for _, days := range []int{0, 89, 91, 400} {
		c.exec(`INSERT INTO agent_calls (id, grant_id, tool, outcome, created_at, last_at)
			SELECT uuidv7(make_interval(days => -$2::int)), $1, 'day ' || $2::int, 'answered', now(), now()`, c.right.Grant, days)
	}
	for _, want := range []int{2, 0} {
		if n, err := c.store.PruneAgentCalls(t.Context()); err != nil || n != want {
			t.Errorf("removed %d, %v, want %d", n, err, want)
		}
	}
	if n := count(t, c.pool, "agent_calls"); n != 2 {
		t.Errorf("%d are left", n)
	}
}
