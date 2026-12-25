package state

import (
	"encoding/binary"
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is the part of the non-interference test that is about allies, who share what they see.
//
// About half of the players have an ally from the start, in both matches. While the alliance holds, the player may see
// all that the ally sees by its own eyes, so nothing of that differs. In most of these pairs the alliance ends during the
// run. After that, and already in the tick in which it ends, the ally and what it alone sees may differ.

const alliesChange = "what allies hide, and former allies"

// A plant is an order for tests that lets a unit of the seat appear, or takes one of any nation away. The payload is
// plantMark, 1 to add and 0 to remove, the column, the row, and the place of the kind or of the unit in the list.
const (
	plantMark   = 0xfd
	plantLength = 14
)

type plantOrder struct {
	side    *side
	kinds   []string
	payload []byte
}

func plantPayload(add byte, h world.Hex, index int) []byte {
	payload := binary.BigEndian.AppendUint16([]byte{plantMark, add}, uint16(h.Col())) //nolint:gosec // On the map.
	payload = binary.BigEndian.AppendUint16(payload, uint16(h.Row()))                 //nolint:gosec // On the map.
	return binary.BigEndian.AppendUint64(payload, uint64(index))                      //nolint:gosec // Not negative.
}

func (o plantOrder) index() int { return int(binary.BigEndian.Uint64(o.payload[6:])) } //nolint:gosec // Small.

func (o plantOrder) owns(s *State, _ world.NationID) bool {
	if o.payload[1] == 1 {
		return true
	}
	_, ok := s.World.Unit(o.side.units[o.index()])
	return ok
}

func (o plantOrder) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if o.payload[1] == 0 {
		return kernel.Accepted, s.World.RemoveUnit(o.side.units[o.index()])
	}
	h, err := world.HexAt(int(binary.BigEndian.Uint16(o.payload[2:])), int(binary.BigEndian.Uint16(o.payload[4:])))
	if err == nil {
		_, err = s.World.AddUnit(nation, o.kinds[o.index()], h)
	}
	return kernel.Accepted, err
}

// alliance is what a pair has if the player has an ally.
type alliance struct {
	nation world.NationID // The ally, or 0.
	// ends is set if the alliance ends during the run.
	ends   bool
	treaty uint32
	// secret is set if the second match differs in what allies hide.
	secret bool
	home   []world.Hex // What the player owns, and where its units start.
	// scouted is the province that a spy of the player shows, or 0.
	scouted world.ProvinceID
	scouts  int // Units that were there before the start only.
	planted int // Units that appeared later in the second match.
}

// chooseAlly makes one of the partners an ally of about half of the players. The ally watches a unit of somebody else far
// from the player, in both matches.
func (p *pair) chooseAlly() {
	rng := p.allyRNG
	if rng.IntN(2) == 0 {
		return
	}
	a := &p.alliance
	a.nation, a.ends = pick(rng, p.partners), rng.IntN(3) > 0
	w := p.plain.State().World
	p.land = landOf(p.t, w)
	for _, l := range p.land {
		if x, _ := w.Province(l.province); x.Owner == p.player {
			a.home = append(a.home, l.hex)
		}
	}
	for _, u := range p.units {
		if u.owner == p.player {
			a.home = append(a.home, u.hex)
		}
	}
	others := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool { return id == p.foe || id == a.nation })
	for range 100 {
		h := pick(rng, p.land).hex
		if p.apart(h) {
			p.units = append(p.units, unitPlan{a.nation, "pikemen", h},
				unitPlan{pick(rng, others), pick(rng, p.kinds), pick(rng, h.Neighbours()[:])})
			return
		}
	}
}

// apart reports whether a place is so far from the player that nothing there can come into its own sight, even if it
// walks both in both matches and in the second one alone.
func (p *pair) apart(h world.Hex) bool {
	return p.alliance.nation != 0 && !slices.ContainsFunc(p.alliance.home, func(own world.Hex) bool {
		return own.Distance(h) < farAway+2*maxSteps
	})
}

// marchesNear reports whether the player may see units of a nation march. They plan their way by the map as their nation
// knows it. What an ally shows that nation may lead them another way, from which the player can guess at an alliance:
// anti-cheat.md says so. So nothing hidden may give such a nation more of the map.
func (p *pair) marchesNear(nation world.NationID) bool {
	return slices.ContainsFunc(p.units, func(u unitPlan) bool {
		return u.owner == nation && !p.isFar[u.hex] && !p.apart(u.hex)
	})
}

// unite signs the alliance before the first tick, and works out what each sees then.
func (p *pair) unite(s *side) {
	p.t.Helper()
	if p.alliance.nation == 0 {
		return
	}
	p.alliance.treaty = p.ally(s.State(), p.alliance.nation, p.player)
	s.vision.Vision().Update(0)
}

// ally signs an alliance and returns the number of the treaty, or 0 if the two have one.
func (p *pair) ally(s *State, a, b world.NationID) uint32 {
	p.t.Helper()
	number, err := s.Treaties.Propose(0, s.Ledger, a, b, []diplomacy.Term{diplomacy.NewPact(diplomacy.PactAlliance, 720)})
	if errors.Is(err, diplomacy.ErrDuplicate) {
		return 0
	}
	if err == nil {
		err = s.accept(0, b, a, number)
	}
	if err != nil {
		p.t.Fatal(err)
	}
	return number
}

// uniteOther signs the alliance in the second match. If that goes on, the ally may have explored other places before, and
// have an ally of its own, which are both no business of the player.
func (p *pair) uniteOther() {
	a, s := &p.alliance, p.other.State()
	a.ends = a.ends || p.long // In a long run what is hidden about the ally shows in how its units starve.
	a.secret = a.secret && (a.ends || !p.marchesNear(a.nation))
	if a.secret && !a.ends {
		id, err := s.World.AddUnit(a.nation, "pikemen", pick(p.allyRNG, p.far))
		if err != nil {
			p.t.Fatal(err)
		}
		p.other.vision.Vision().Update(0)
		if err := s.World.RemoveUnit(id); err != nil {
			p.t.Fatal(err)
		}
		a.scouts++
		p.used[alliesChange] = true
		others := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
			return id == p.foe || slices.Contains(p.partners, id) || slices.Contains(p.other.feud[:], id) || slices.Contains(p.other.siege[:], id) ||
				p.marchesNear(id)
		})
		if len(others) > 0 {
			p.ally(s, a.nation, pick(p.allyRNG, others))
		}
	}
	p.unite(p.other)
}

// planAllies plans how the alliance ends, and what differs in the second match then. If it goes on, the ally sends a
// spy.
func (p *pair) planAllies() {
	a, rng := &p.alliance, p.allyRNG
	if a.nation == 0 {
		return
	}
	if !a.ends {
		if key, ok := p.foreign(a.nation, p.player); ok && a.secret {
			spy := p.hire(p.other, a.nation)
			p.commandAt(kernel.Tick(rng.IntN(250)), alliesChange, p.seats[a.nation], p.pack(spyInCommand(spy, scouts, key)))
		}
		return
	}
	end := 20 + kernel.Tick(rng.IntN(180))
	breaker, broken := p.player, a.nation
	if rng.IntN(2) == 0 {
		breaker, broken = broken, breaker
	}
	p.plan = append(p.plan, planned{
		tick: end, seat: p.seats[breaker], payload: p.pack(breakWith(p.keys[broken], a.treaty)), want: kernel.Accepted,
	})
	if !a.secret {
		return
	}
	// The first change comes in the same tick, right after the end.
	next := end
	at := func(seat kernel.Seat, payload []byte) {
		p.commandAt(next, alliesChange, seat, payload)
		next = end + kernel.Tick(rng.IntN(100))
	}
	w := p.plain.State().World
	var spots []world.Hex
	for _, u := range p.units {
		if u.owner == a.nation && p.quiet(u.hex) {
			spots = append(spots, u.hex)
		}
	}
	for x := range w.Provinces() {
		if town, ok := w.Town(x.Town); ok && x.Owner == a.nation && p.quiet(town.Hex) {
			spots = append(spots, town.Hex)
		}
	}
	if len(spots) == 0 {
		return
	}
	for range 1 + rng.IntN(3) {
		owner := a.nation
		if other := pick(rng, p.rivals); rng.IntN(2) == 0 && other != p.foe {
			owner = other
		}
		at(p.seats[owner], plantPayload(1, pick(rng, spots), rng.IntN(len(p.kinds))))
	}
	for i, u := range p.units {
		if u.owner == p.player || p.isFar[u.hex] || !p.quiet(u.hex) {
			continue
		}
		if rng.IntN(2) == 0 {
			at(p.seats[u.owner], plantPayload(0, u.hex, i))
			continue
		}
		for range 1 + rng.IntN(maxSteps) {
			at(p.seats[u.owner], walk(byServerID, uint64(i), rng.IntN(6))) //nolint:gosec // Small.
		}
	}
}

// quiet reports whether neither the player nor its spy can see what goes on around a place once the alliance is over.
func (p *pair) quiet(h world.Hex) bool {
	w := p.plain.State().World
	return p.apart(h) && !slices.ContainsFunc(h.Range(2*maxSteps), func(near world.Hex) bool {
		return p.alliance.scouted != 0 && w.Tile(near).Province == p.alliance.scouted
	})
}

// These are mistakes in the sharing of sight.
func init() {
	leaks["what a former ally sees"] = func(p *pair, s *side, batch []delivery) []delivery {
		a := p.alliance.nation
		if a == 0 || s.State().Treaties.Allied(p.player, a) {
			return batch
		}
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for c := range s.vision.Vision().Contacts(a) {
				view.Units = append(view.Units, &pb.Unit{
					Column: uint32(c.Hex.Col()), Row: uint32(c.Hex.Row()), Owner: p.keys[c.Owner], //nolint:gosec // On the map.
				})
			}
		})
	}
	leaks["what an ally remembers and what its spies and allies show it"] = func(p *pair, s *side, batch []delivery) []delivery {
		a := p.alliance.nation
		if a == 0 || !s.State().Treaties.Allied(p.player, a) {
			return batch
		}
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for x := range s.State().World.Provinces() {
				if town, ok := s.State().World.Town(x.Town); ok && s.vision.Vision().Level(a, town.Hex) != vision.Unexplored {
					view.Towns = append(view.Towns, &pb.Town{Column: uint32(town.Hex.Col()), Row: uint32(town.Hex.Row())}) //nolint:gosec // On the map.
				}
			}
		})
	}
}
