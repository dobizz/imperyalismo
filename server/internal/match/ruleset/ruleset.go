// Package ruleset connects the game rules to the matches that a program runs or replays, so that all programs agree on them.
package ruleset

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
)

// Version names the game rules of this program. A match never changes rules by itself: a server refuses one that began with
// another version.
//
// Raise the number in the same change as anything that can make a running match go on differently, or that changes its
// state hash. That is nearly every change of behaviour in internal/sim, and always one of world.SnapshotVersion. A change of
// only content/ has the content hash for this. See "Ruleset version" in docs/design/architecture.md.
//
// What follows the number is the fingerprint of a match that the tests play with these rules. If you forget to raise the
// version, TestVersionIsRaisedWithTheRules fails and says what to write here. It cannot notice a rule that its match does not
// touch, so then raise the number yourself and leave the fingerprint.
const Version = "5-a059454d2a8d"

// New returns the rules of this program with some game data.
func New(set *content.Set) match.Rules {
	return match.Rules{
		Version: Version, ContentHash: set.Hash[:],
		New: func(setup match.Setup) (match.Game, error) {
			return state.New(state.Config{Content: set, Seed: setup.Seed, Seats: setup.Seats, Days: setup.Days, EndTick: setup.EndTick})
		},
		Restore: func(snapshot []byte, endTick kernel.Tick) (match.Game, error) {
			m, err := state.Restore(snapshot, set)
			if err != nil {
				return nil, err
			}
			return m, m.EndAt(endTick)
		},
	}
}
