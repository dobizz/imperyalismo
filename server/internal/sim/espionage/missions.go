package espionage

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Run is the economy tick: scouted provinces go out of sight, and missions end whose time is over. An error means
// that the state can no longer be trusted.
func (e *Espionage) Run(m Match, tick kernel.Tick, random *kernel.Stream) error {
	seed, err := drawSeed(random)
	if err != nil {
		return err
	}
	for i := range e.nations {
		n := &e.nations[i]
		before := len(n.sights)
		n.sights = slices.DeleteFunc(n.sights, func(s sight) bool { return s.until <= tick })
		if len(n.sights) != before {
			e.revision++
		}
	}
	for i := range e.nations {
		n := &e.nations[i]
		for _, s := range slices.Clone(n.spies) { // A spy can be lost on the way.
			if s.duty.away() && s.until <= tick {
				if err := e.finish(m, tick, seed, n, s); err != nil {
					return fmt.Errorf("spy %d of nation %d: %w", s.number, n.id, err)
				}
			}
		}
	}
	return nil
}

// drawSeed takes the seed of all draws of a tick from the stream of the match. It takes the same amount in every
// tick, whether or not a mission ends, so nothing that anybody does shifts what comes later.
func drawSeed(random *kernel.Stream) ([]byte, error) {
	var seed []byte
	for range 4 {
		n, err := random.Int64N(math.MaxInt64)
		if err != nil {
			return nil, err
		}
		seed = binary.BigEndian.AppendUint64(seed, uint64(n)) //nolint:gosec // Not negative.
	}
	return seed, nil
}

// draw returns a number below limit. It depends only on the seed of the tick, the nation, the number of its spy and
// what the draw is for, so the missions of others never change it.
func draw(seed []byte, n *nation, number uint32, what string, limit int64) (int64, error) {
	stream, err := kernel.NewStream(seed, fmt.Sprintf("espionage/%d/%d/%s", n.id, number, what))
	if err != nil {
		return 0, err
	}
	return stream.Int64N(limit)
}

// chance draws whether something with a chance in percent happens.
func chance(seed []byte, n *nation, number uint32, what string, percent int64) (bool, error) {
	roll, err := draw(seed, n, number, what, 100)
	return roll < percent, err
}

// finish ends a mission. Success and capture are two draws, so a spy can do its work and be caught after that.
func (e *Espionage) finish(m Match, tick kernel.Tick, seed []byte, n *nation, s spy) error {
	entry := Entry{
		Tick: tick, Mission: s.duty, Nation: s.target, Spy: s.number, Province: s.province, Technology: s.technology,
	}
	succeeds, err := chance(seed, n, s.number, "success", e.rules.success(s.duty, s.skill))
	if err != nil {
		return err
	}
	if succeeds {
		if entry.Outcome, err = e.act(m, tick, seed, n, s); err != nil {
			return err
		}
	}
	if entry.Outcome == Success && s.duty == Scout {
		entry.Until = tick + e.rules.sight
	}
	victim := e.nation(s.target)
	entry.Captured, err = chance(seed, n, s.number, "capture", e.rules.capture(s.duty, victim.counter()))
	if err != nil {
		return err
	}
	_, back := e.find(n.id, s.number)
	*back = spy{number: s.number, skill: s.skill}
	if entry.Outcome == Success {
		back.skill = min(s.skill+1, e.rules.mostSkill)
	}
	if entry.Captured {
		n.drop(s.number)
		if err := m.Relations.Record(diplomacy.SpyCaught, n.id, victim.id); err != nil {
			return err
		}
		if m.Wars != nil {
			m.Wars.Wronged(tick, n.id, victim.id)
		}
		e.tell(victim, Entry{Tick: tick, Outcome: Caught, Mission: s.duty, Nation: n.id})
	}
	e.tell(n, entry)
	e.revision++
	return nil
}

// act does what a mission is for.
func (e *Espionage) act(m Match, tick kernel.Tick, seed []byte, n *nation, s spy) (Outcome, error) {
	switch s.duty {
	case Scout:
		n.watch(s.province, tick+e.rules.sight)
	case Steal:
		// The spy may have come too late: the nation has learned it since, or the target has left the game.
		if !m.Tech.Knows(s.target, s.technology) || !m.Tech.CanLearn(n.id, s.technology) || !ownsLand(m.World, s.target) {
			return Nothing, nil
		}
		// It adds nothing before the year of the technology. Nobody can start such a mission.
		if err := m.Tech.Advance(tick, n.id, s.technology, e.rules.stolen); err != nil {
			return Nothing, nil //nolint:nilerr // See above.
		}
	default: // Sabotage
		at, _ := m.World.Province(s.province)
		count := m.Economy.Working(s.province)
		if at.Owner != s.target || count == 0 {
			return Nothing, nil
		}
		which, err := draw(seed, n, s.number, "building", int64(count))
		if err != nil {
			return Failure, err
		}
		m.Economy.Sabotage(s.province, int(which), tick+e.rules.standstill)
	}
	return Success, nil
}

// watch makes a nation see a province up to a tick, or longer if it does already.
func (n *nation) watch(province world.ProvinceID, until kernel.Tick) {
	i, found := slices.BinarySearchFunc(n.sights, province, func(s sight, id world.ProvinceID) int { return int(s.province) - int(id) })
	if !found {
		n.sights = slices.Insert(n.sights, i, sight{province: province})
	}
	n.sights[i].until = max(n.sights[i].until, until)
}

// counter returns the skill of all counter-spies of a nation together.
func (n *nation) counter() (skill int64) {
	for _, s := range n.spies {
		if s.duty == Counter {
			skill += int64(s.skill)
		}
	}
	return skill
}

// tell adds an entry for a nation, and drops the oldest if there are too many.
func (e *Espionage) tell(n *nation, entry Entry) {
	n.told++
	entry.Number = n.told
	n.entries = append(n.entries, entry)
	if over := len(n.entries) - e.rules.mostEntries; over > 0 {
		n.entries = slices.Delete(n.entries, 0, over)
	}
}

func ownsLand(w *world.World, id world.NationID) bool {
	for p := range w.Provinces() {
		if p.Owner == id {
			return true
		}
	}
	return false
}
