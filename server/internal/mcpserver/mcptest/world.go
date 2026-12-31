package mcptest

import (
	"context"
	"encoding/json"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// Catalogue is a small one for servers whose rules do not matter.
func Catalogue() []byte {
	lists := map[string]any{"limits": map[string]int{"seats": 16}}
	for _, name := range []string{"goods", "buildings", "units", "techs", "nations", "provinces", "events"} {
		lists[name] = []map[string]string{{"key": "a_" + name}, {"key": "b_" + name}}
	}
	data, err := json.Marshal(lists)
	if err != nil {
		panic(err)
	}
	return data
}

// Everyone is a player who has let every agent read one match, from one seat.
type Everyone struct {
	Match store.MatchID
	Seat  int
	// More holds the scopes that every agent has besides game:read.
	More []string
}

// UserOf returns a player with the name of the subject.
func (Everyone) UserOf(_ context.Context, identity store.Identity) (store.User, error) {
	return store.User{ID: store.UserID(identity.Subject), Status: store.StatusActive}, nil
}

// AgentSeat returns the seat in the match, and store.ErrNotFound for every other match.
func (e Everyone) AgentSeat(_ context.Context, _ store.UserID, match, _ string) (store.AgentSeat, error) {
	if match != string(e.Match) {
		return store.AgentSeat{}, store.ErrNotFound
	}
	return store.AgentSeat{Match: e.Match, No: e.Seat, Scopes: append([]string{"game:read"}, e.More...)}, nil
}

// AgentPlaces returns the one match.
func (e Everyone) AgentPlaces(ctx context.Context, user store.UserID, client string) ([]store.AgentPlace, error) {
	seat, err := e.AgentSeat(ctx, user, string(e.Match), client)
	return []store.AgentPlace{{AgentSeat: seat, Status: "running"}}, err
}

// HasAccess says that everybody has paid.
func (Everyone) HasAccess(context.Context, store.UserID, time.Time) (bool, error) { return true, nil }

// Unlimited lets agents call as often as they like, and writes nothing down.
type Unlimited struct{}

// AgentCall never lets a player wait.
func (Unlimited) AgentCall(string) time.Duration { return 0 }

// AgentRead never lets a player wait.
func (Unlimited) AgentRead(store.UserID) time.Duration { return 0 }

// Read always has a token.
func (Unlimited) Read(store.MatchID, int) error { return nil }

// Add forgets a call.
func (Unlimited) Add(store.AgentCall) {}

// Called counts nothing.
func (Unlimited) Called(string, string) {}

// Refused counts nothing.
func (Unlimited) Refused(string) {}
