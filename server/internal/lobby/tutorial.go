package lobby

import (
	"context"
	"crypto/rand"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	tutorialName = "Tutorial"
	// tutorialDays sets the pace of the calendar, which is that of the shortest match.
	tutorialDays = 7
	// tutorialTicks is how long a tutorial lasts that nobody ends: two days, so that who comes back the next day finds it.
	tutorialTicks = 2 * ticksPerDay
)

// TutorialSeats are the nations of a tutorial, that of the player first. The others are bots of the easy level. Everybody gets the
// same, because the steps of the guide must work with it: England is small, has land for more farms and needs no governor's seat,
// and Portugal sells timber soon.
var TutorialSeats = []string{"england", "portugal"}

// Tutorial returns the match in which the player learns the game, and makes and starts one if there is none that goes on. It is a
// real match under the usual rules, but it does not count towards the active matches, so no limit refuses it. It returns
// ErrTooFewNations if the game data has no nations for it.
func (l *Lobby) Tutorial(ctx context.Context, player store.UserID) (store.Match, error) {
	for _, nation := range TutorialSeats {
		if _, known := slices.BinarySearch(l.cfg.Nations, nation); !known {
			return store.Match{}, ErrTooFewNations
		}
	}
	seed := make([]byte, seedSize)
	_, _ = rand.Read(seed) // It never fails: it ends the program instead.
	id, err := l.store.Tutorial(ctx, store.NewMatch{
		Name: tutorialName, Host: player, DurationDays: tutorialDays, EndTick: tutorialTicks, MaxSeats: len(TutorialSeats),
		Private: true, InviteCode: rand.Text(), BotLevels: []string{"easy"},
		RulesetVersion: l.cfg.RulesetVersion, ContentHash: l.cfg.ContentHash, Seed: seed,
	}, TutorialSeats)
	if err != nil {
		return store.Match{}, err
	}
	return l.store.Match(ctx, id)
}
