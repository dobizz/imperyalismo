package espionage

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid espionage balance")

// Mission is what a spy does. Saved matches hold these numbers, so add new ones at the end.
type Mission uint8

// The missions.
const (
	// Idle is for a spy that does nothing.
	Idle Mission = iota
	// Scout lets the nation see a province for a while.
	Scout
	// Steal adds to the progress of a technology that the other nation knows.
	Steal
	// Sabotage stops a building in a province for a while.
	Sabotage
	// Counter is the standing duty at home. It has no price, no end and no chance of its own.
	Counter

	missionCount = iota
)

// away reports whether a spy with this mission is abroad.
func (m Mission) away() bool { return m == Scout || m == Steal || m == Sabotage }

// missionNames are part of the keys of the balance numbers.
var missionNames = [missionCount]string{Scout: "scout", Steal: "steal", Sabotage: "sabotage"}

// rules is what the content says. It never changes.
type rules struct {
	mostSpies    int
	recruitPrice kernel.Quantity
	mostSkill    uint8
	perSkill     int64 // Percentage points of success for each level of skill above the first.
	mostSuccess  int64 // Percent.
	perCounter   int64 // Percentage points of capture for each level of skill of the counter-spies.
	mostCapture  int64 // Percent.
	mostEntries  int
	sight        kernel.Tick // How long a scouted province is visible.
	stolen       int64       // Percent of the work on a technology.
	standstill   kernel.Tick // How long a sabotaged building does not work.
	missions     [missionCount]missionRule
}

type missionRule struct {
	price            kernel.Quantity
	minutes          int64
	success, capture int64 // Percent, for a spy without experience and without counter-spies.
}

func newRules(set *content.Set) (*rules, error) {
	const (
		largeMoney   = 1_000_000_000
		largeMinutes = 1_000_000
	)
	var problems []error
	number := func(key string, least, most int64) int64 {
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < least || p.Value > most {
			problems = append(problems, fmt.Errorf("%w: %s must be from %d to %d", ErrBalance, key, least, most))
			return least
		}
		return p.Value
	}
	minutes := func(key string) kernel.Tick {
		return kernel.Tick(number(key, 1, largeMinutes)) * kernel.Tick(kernel.Economy)
	}
	r := &rules{
		mostSpies:    int(number("spy_maximum", 0, 100)),
		recruitPrice: kernel.Quantity(number("spy_recruit_money", 1, largeMoney)),
		mostSkill:    uint8(number("spy_skill_maximum", 1, 100)), //nolint:gosec // At most 100.
		perSkill:     number("spy_skill_success_percent", 0, 100),
		mostSuccess:  number("spy_success_maximum_percent", 0, 100),
		perCounter:   number("spy_counter_capture_percent", 0, 100),
		mostCapture:  number("spy_capture_maximum_percent", 0, 100),
		mostEntries:  int(number("spy_reports_maximum", 1, 1000)),
		sight:        minutes("spy_scout_sight_minutes"),
		stolen:       number("spy_steal_progress_percent", 1, 100),
		standstill:   minutes("spy_sabotage_stop_minutes"),
	}
	for m := range Mission(missionCount) {
		if m.away() {
			key := "spy_" + missionNames[m] + "_"
			r.missions[m] = missionRule{
				price:   kernel.Quantity(number(key+"money", 1, largeMoney)),
				minutes: number(key+"minutes", 1, largeMinutes),
				success: number(key+"success_percent", 0, r.mostSuccess),
				capture: number(key+"capture_percent", 0, r.mostCapture),
			}
		}
	}
	return r, errors.Join(problems...)
}

// success returns the chance that a mission succeeds, in percent. This is the number that the player sees and the
// one that is drawn against, so it must not depend on anything that the player does not know.
func (r *rules) success(m Mission, skill uint8) int64 {
	return min(r.missions[m].success+int64(skill-1)*r.perSkill, r.mostSuccess)
}

// capture returns the chance that a spy is caught, in percent, given the skill of all counter-spies of the target
// together. With 0 it is the least it can be, which is what the player sees.
func (r *rules) capture(m Mission, counter int64) int64 {
	return min(r.missions[m].capture+counter*r.perCounter, r.mostCapture)
}

// end returns the tick at which a mission ends that begins at a tick. Like all orders it takes a number of economy
// ticks, of which the first is the next one.
func (r *rules) end(m Mission, tick kernel.Tick) kernel.Tick {
	const step = kernel.Tick(kernel.Economy)
	return (tick/step + kernel.Tick(r.missions[m].minutes)) * step
}
