package store_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// ticketFor returns a store with a ticket "t" of alice, whose session is "s", for a match.
func ticketFor(t *testing.T) (*store.Store, *pgxpool.Pool, store.SocketTicket) {
	t.Helper()
	s, pool, lease := started(t)
	alice := signIn(t, s, "alice")
	if err := s.CreateSession(t.Context(), alice.ID, []byte("s"), "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.IssueTicket(t.Context(), []byte("t"), []byte("s"), lease.Match, time.Minute); err != nil {
		t.Fatal(err)
	}
	return s, pool, store.SocketTicket{User: alice.ID, Match: lease.Match, Session: []byte("s")}
}

// Both servers of a pair could get the same ticket at the same moment, so this needs the real database.
func TestTicketWorksOnce(t *testing.T) {
	t.Parallel()
	s, _, want := ticketFor(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	redeemed := 0
	for range 8 {
		wg.Go(func() {
			got, err := s.RedeemTicket(t.Context(), []byte("t"))
			if err != nil {
				wantErr(t, "used ticket", err, store.ErrNotFound)
				return
			}
			if got.User != want.User || got.Match != want.Match || !slices.Equal(got.Session, want.Session) {
				t.Errorf("ticket = %+v, want %+v", got, want)
			}
			mu.Lock()
			defer mu.Unlock()
			redeemed++
		})
	}
	wait.Done(t, time.Minute, "the tickets to be used", wg.Wait)
	if redeemed != 1 {
		t.Errorf("redeemed %d times", redeemed)
	}
}

func TestTicketsThatDoNotWork(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"expired":           "UPDATE socket_tickets SET expires_at = now()",
		"session revoked":   "UPDATE sessions SET revoked_at = now()",
		"session expired":   "UPDATE sessions SET expires_at = now()",
		"account banned":    "UPDATE users SET status = 'banned'",
		"account suspended": "UPDATE users SET status = 'suspended'",
		"account deleted":   "DELETE FROM users",
		"match deleted":     "DELETE FROM matches",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, pool, _ := ticketFor(t)
			if _, err := pool.Exec(t.Context(), change); err != nil {
				t.Fatal(err)
			}
			_, err := s.RedeemTicket(t.Context(), []byte("t"))
			wantErr(t, name, err, store.ErrNotFound)
			if n := count(t, pool, "socket_tickets"); n != 0 {
				t.Errorf("%d tickets are left", n)
			}
		})
	}
}

func TestIssueTicketRemovesExpiredOnes(t *testing.T) {
	t.Parallel()
	s, pool, ticket := ticketFor(t)
	issue := func(name string, lasts time.Duration) {
		t.Helper()
		if err := s.IssueTicket(t.Context(), []byte(name), ticket.Session, ticket.Match, lasts); err != nil {
			t.Fatal(err)
		}
	}
	issue("over", -time.Second)
	issue("new", time.Minute)
	if n := count(t, pool, "socket_tickets"); n != 2 {
		t.Errorf("%d tickets, want the two that work", n)
	}
	if err := s.IssueTicket(t.Context(), []byte("x"), []byte("no session"), ticket.Match, time.Minute); err == nil {
		t.Error("a ticket without a session was issued")
	}
}
