package state

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is the part of the non-interference test that is about spies.

// quickSpies makes missions end at the first economy tick, which is within a short run.
//
// Counter-spies raise the chance that spies are caught, which the player may notice in the long run, and a spy that
// is caught is told to its victim. Both are rules of the game and no leaks, so here counter-spies have no effect
// and only saboteurs are caught.
var quickSpies = spyNumbers(map[string]string{
	"spy_scout_minutes": "1", "spy_steal_minutes": "1", "spy_sabotage_minutes": "1", "spy_scout_sight_minutes": "1",
	"spy_scout_capture_percent": "0", "spy_steal_capture_percent": "0", "spy_counter_capture_percent": "0",
})

// hire gives a nation a spy and the money for a mission, and returns the number of the spy.
func (p *pair) hire(s *side, nation world.NationID) uint32 {
	p.t.Helper()
	if err := s.State().Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(nation), Asset: economy.Money, Amount: 500_000, Reason: economy.Endowment,
	}); err != nil {
		p.t.Fatal(err)
	}
	before := len(s.State().Espionage.Report(nation).Spies)
	if r, err := s.State().Espionage.Recruit(s.State().spyMatch(), nation); err != nil || r == kernel.NotAble && before < 4 {
		p.t.Fatal(r, err)
	}
	spies := s.State().Espionage.Report(nation).Spies
	return spies[len(spies)-1].Number
}

// hirePlayer gives the player four spies in both matches.
func (p *pair) hirePlayer() {
	for range 4 {
		p.hire(p.plain, p.player)
		p.hire(p.other, p.player)
	}
}

// foreign returns a province of another nation that a nation knows in the second match, and its owner. Those of
// the one that is left out do not count.
func (p *pair) foreign(nation, except world.NationID) (key string, ok bool) {
	var keys []string
	for x := range p.other.State().World.Provinces() {
		if x.Sea || !p.plain.State().World.IsPlayer(x.Owner) || x.Owner == nation || x.Owner == except {
			continue
		}
		if _, known := p.other.vision.Vision().KnownOwner(nation, x.ID); known {
			keys = append(keys, x.Key)
		}
	}
	if len(keys) == 0 {
		return "", false
	}
	return pick(p.rng, keys), true
}

// secretMissions sends spies of others, also against the player, who must not notice.
func (p *pair) secretMissions() {
	const change = "missions of others"
	thief := pick(p.rng, p.rivals)
	spy := p.hire(p.other, thief)
	victim := p.player
	if p.rng.IntN(2) == 0 {
		victim, _ = p.twoRivals()
	}
	if keys := p.openTechs(p.other, thief); len(keys) > 0 && victim != thief {
		p.command(change, p.seats[thief], p.pack(stealCommand(spy, p.keys[victim], pick(p.rng, keys))))
	}
	scout := pick(p.rng, p.rivals)
	if key, ok := p.foreign(scout, 0); ok {
		p.command(change, p.seats[scout], p.pack(spyInCommand(p.hire(p.other, scout), scouts, key)))
	}
}

// secretGuards gives counter-spies to others, most of all to the target of the player.
func (p *pair) secretGuards() {
	for _, nation := range []world.NationID{p.target, pick(p.rng, p.rivals)} {
		for range 1 + p.rng.IntN(2) {
			p.command("counter-spies of others", p.seats[nation], p.pack(guardHomeCommand(p.hire(p.other, nation))))
		}
	}
}

// secretSabotage stops buildings of others from the start, and sends a saboteur against another nation than the
// player.
func (p *pair) secretSabotage() {
	const change = "sabotage of others"
	s := p.other.State()
	for x := range s.World.Provinces() {
		if working := s.Economy.Working(x.ID); x.Owner != p.player && working > 0 && p.rng.IntN(20) == 0 {
			s.Economy.Sabotage(x.ID, p.rng.IntN(working), 1_000_000)
			p.used[change] = true
		}
	}
	thief := pick(p.rng, p.rivals)
	if key, ok := p.foreign(thief, p.player); ok {
		p.command(change, p.seats[thief], p.pack(spyInCommand(p.hire(p.other, thief), sabotages, key)))
	}
}

// planSpies lets the player use its spies, and try what it may not.
func (p *pair) planSpies(both func(kernel.Seat, kernel.Result, []byte)) {
	const refused = kernel.InvalidTarget
	at := func(tick kernel.Tick, want kernel.Result, command *pb.Command) {
		p.plan = append(p.plan, planned{tick: tick, seat: p.seat, payload: p.pack(command), want: want})
	}
	early := func() kernel.Tick { return kernel.Tick(p.rng.IntN(280)) }

	// All that a mission finds must be the same in both matches: a report of success tells something, as it should.
	scouted, sabotaged := p.spyTargets()
	if scouted != "" {
		at(early(), kernel.Accepted, spyInCommand(1, scouts, scouted))
	}
	if victim, key, ok := p.sharedSecret(); ok {
		at(early(), kernel.Accepted, stealCommand(2, p.keys[victim], key))
	}
	if sabotaged != "" {
		at(early(), kernel.Accepted, spyInCommand(3, sabotages, sabotaged))
	}
	// Whether the target knows this differs, and the answer must not tell.
	if p.asked != "" {
		at(100, kernel.Accepted, stealCommand(4, p.keys[p.target], p.asked))
		at(150, kernel.Accepted, recallSpyCommand(4))
	}
	at(200, kernel.Accepted, guardHomeCommand(4))
	at(305, kernel.Accepted, dismissSpyCommand(4))

	both(p.seat, refused, p.pack(recallSpyCommand(9)))
	both(p.seat, refused, p.pack(dismissSpyCommand(9)))
	at(early(), refused, spyInCommand(1, sabotages, "atlantis"))
	at(early(), refused, stealCommand(1, "atlantis", lateTech))
	at(early(), kernel.NotAble, stealCommand(1, p.keys[p.target], lateTech))
	for x := range p.plain.State().World.Provinces() { // One that is hidden.
		if town, ok := p.plain.State().World.Town(x.Town); ok && x.Owner != p.player && p.isFar[town.Hex] {
			if _, known := p.plain.vision.Vision().KnownOwner(p.player, x.ID); !known {
				at(early(), refused, spyInCommand(1, scouts, x.Key))
				return
			}
		}
	}
}

// spyTargets returns a province that the player can scout and one that it can sabotage, or nothing.
//
// Nothing that differs between the matches can come into sight in the first one. In the second one some building
// works in both matches, whatever else happens there.
func (p *pair) spyTargets() (scouted, sabotaged string) {
	w := p.plain.State().World
	if p.land == nil {
		p.land = landOf(p.t, w)
	}
	// Units that differ start in hexes that are far, and walk or march at most maxSteps.
	risky := map[world.ProvinceID]bool{} // For lookup only.
	for _, l := range p.land {
		if p.isFar[l.hex] {
			risky[l.province] = true
		}
	}
	var safe, busy []string
	ids := map[string]world.ProvinceID{} // For lookup only.
	for x := range w.Provinces() {
		if x.Sea || x.Owner == p.player {
			continue
		}
		if owner, known := p.plain.vision.Vision().KnownOwner(p.player, x.ID); !known || !w.IsPlayer(owner) {
			continue
		}
		if !risky[x.ID] {
			safe = append(safe, x.Key)
			ids[x.Key] = x.ID
		}
		if min(p.plain.State().Economy.Working(x.ID), p.other.State().Economy.Working(x.ID)) > 2 {
			busy = append(busy, x.Key)
		}
	}
	if len(safe) > 0 {
		scouted = pick(p.rng, safe)
		p.alliance.scouted = ids[scouted]
	}
	if len(busy) > 0 {
		sabotaged = pick(p.rng, busy)
	}
	return scouted, sabotaged
}

// sharedSecret returns a technology that the player can learn and that another nation knows in both matches, and
// whether there is one.
func (p *pair) sharedSecret() (victim world.NationID, key string, ok bool) {
	keys := p.openTechs(p.plain, p.player)
	start := p.rng.IntN(len(p.rivals))
	for _, victim := range slices.Concat(p.rivals[start:], p.rivals[:start]) {
		for _, key := range keys {
			ref := content.TechRef(key)
			if p.plain.State().Tech.Knows(victim, ref) && p.other.State().Tech.Knows(victim, ref) {
				return victim, key, true
			}
		}
	}
	return 0, "", false
}

// successes returns the kinds of missions in which the player succeeded.
func (p *pair) successes() (missions []string) {
	view, _ := p.plain.View(p.seat)
	for _, r := range view.GetEspionage().GetReports() {
		if r.GetOutcome() == pb.SpyOutcome_SPY_OUTCOME_SUCCESS {
			missions = append(missions, r.GetMission().String())
		}
	}
	return missions
}

// The shown chance of capture is the least that it can be, so counter-spies must not show in it, but they do work.
func TestCounterSpiesWorkUnseen(t *testing.T) {
	t.Parallel()
	m, _ := newSpyDuel(t, "0", "0")
	england, _ := m.State().Nation(1)
	france, _ := m.State().Nation(2)
	near := provinceOf(t, m, 2, true)
	shown := func() *pb.SpyChance {
		view, _ := m.View(1)
		return view.GetEspionage().GetSpies()[0].GetChances()[0]
	}
	send(t, m, 1, recruitSpyCommand())
	before := shown()
	for number := range uint32(4) {
		send(t, m, 2, recruitSpyCommand())
		send(t, m, 2, guardHomeCommand(number+1))
	}
	if after := shown(); after.GetLeastCapturePercent() != 0 || after.GetSuccessPercent() != before.GetSuccessPercent() {
		t.Errorf("the chances went from %v to %v", before, after)
	}
	caught := 0
	for range 20 {
		if !m.State().Espionage.Has(england, 1) {
			break
		}
		setMoney(t, m, england, 1_000_000)
		send(t, m, 1, spyInCommand(1, scouts, near.Key))
		steps(t, m, (m.Tick()/300+1)*300)
	}
	for _, x := range m.State().Espionage.Report(france).Entries {
		if x.Outcome == espionage.Caught {
			caught++
		}
	}
	if caught != 1 {
		t.Errorf("four counter-spies caught %d spies", caught)
	}
}
