package state

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"unsafe"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is the key test of docs/design/anti-cheat.md. It builds pairs of matches that are the same in
// everything that one player can know, and different elsewhere. That player must receive the same bytes
// from both.
//
// For a new part of the state, add a change to hiddenChanges. If players get it in a new kind of message,
// such as a notice, add that to deliver. Nothing in the simulation makes notices yet.

const (
	pairCount = 500
	// longPairs of them run past the first governance tick.
	longPairs = 10
	// minUses is how many pairs must have each hidden change, so that none silently drops out.
	minUses = 50
	// farAway is the least distance of a hidden unit from what the player sees at the start. The hidden ones
	// walk maxSteps at most, no unit sees further than a few hexes, and those of the player can march about 24
	// hexes until recallTick.
	farAway  = 35
	maxSteps = 6
	// fleeing is how many hexes the fastest unit, a frigate, flees in a short run. So one that flees starts this
	// much further away.
	fleeing = 40
	// recallTick is when all units of the player stop. One that was sent to the other side of a sea would look
	// for a way round it, and meet in a long run what differs between the matches.
	recallTick = 311
)

// A walk is an order for tests that moves a unit one hex at once, which changes what is seen far sooner than a
// march. The payload is walkMark, the kind of ID, the ID and a direction.
//
// Rivals march with a drill, which names units by their server IDs, as their IDs may differ between the
// worlds. The payload is drillMark, the place of the unit in the list, the column and row of the goal, and
// whether it stops instead.
const (
	walkMark   = 0xff // Never starts a Command.
	byViewerID = 1    // As a player names a unit.
	byServerID = 2    // For the other seats, whose IDs may differ between the worlds.
	walkLength = 11

	drillMark   = 0xfe
	drillLength = 14
)

func walk(kind byte, id uint64, direction int) []byte {
	payload := binary.BigEndian.AppendUint64([]byte{walkMark, kind}, id)
	return append(payload, byte(direction)) //nolint:gosec // 0 to 5.
}

// side is one of the two matches.
type side struct {
	*Match
	units []world.UnitID // Those that are in both matches, in the same order.
	feed  *vision.Feed
	// tap has what happened in the last tick, for the planted leaks.
	tap *tap
	got []delivery
	// leaked is what the player would have received instead with each planted leak.
	leaked map[string][]delivery
	// read is what the agent of the player gets.
	read []delivery
	// The player's nation takes all others for hostile, except its partners. The foe takes the player's for
	// hostile, and those of the feud each other.
	player, foe world.NationID
	partners    []world.NationID
	feud        [2]world.NationID
	// Those of the siege are hostile to each other too.
	siege [2]world.NationID
}

// tap hands the news on to vision and keeps a copy of who struck whom and which units went, until the next tick.
type tap struct {
	vision.News
	strikes []military.Strike
	ended   []military.Ended
}

func (t *tap) Strikes() []military.Strike {
	t.strikes = t.News.Strikes()
	return slices.Clone(t.strikes)
}

func (t *tap) Ended() []military.Ended {
	t.ended = t.News.Ended()
	return slices.Clone(t.ended)
}

// delivery is one thing that the player receives.
type delivery struct {
	what string
	tick kernel.Tick
	data []byte
}

// unit resolves the unit of a walk.
func (s *side) unit(nation world.NationID, payload []byte) (world.UnitID, bool) {
	id := binary.BigEndian.Uint64(payload[2:])
	if payload[1] == byViewerID {
		return s.vision.Vision().Unit(nation, id)
	}
	return world.UnitID(id), true //nolint:gosec // It came from a UnitID.
}

func drill(unit uint64, goal world.Hex, stop bool) []byte {
	payload := binary.BigEndian.AppendUint64([]byte{drillMark}, unit)
	payload = binary.BigEndian.AppendUint16(payload, uint16(goal.Col())) //nolint:gosec // On the map.
	payload = binary.BigEndian.AppendUint16(payload, uint16(goal.Row())) //nolint:gosec // On the map.
	if stop {
		return append(payload, 1)
	}
	return append(payload, 0)
}

type drillOrder []byte

func (o drillOrder) unit() world.UnitID {
	return world.UnitID(binary.BigEndian.Uint64(o[1:])) //nolint:gosec // It came from a UnitID.
}

func (o drillOrder) owns(s *State, nation world.NationID) bool {
	u, ok := s.World.Unit(o.unit())
	return ok && u.Owner == nation
}

func (o drillOrder) apply(s *State, _ kernel.Tick, _ *kernel.Stream, _ world.NationID) (kernel.Result, error) {
	u, _ := s.World.Unit(o.unit())
	if o[drillLength-1] != 0 {
		s.Military.Halt(u.ID)
		return kernel.Accepted, nil
	}
	goal, err := world.HexAt(int(binary.BigEndian.Uint16(o[9:])), int(binary.BigEndian.Uint16(o[11:])))
	if err != nil {
		return 0, err
	}
	return s.Military.Move(s.World, s.sight(), []world.Unit{u}, goal, military.Manner{}), nil
}

type walkOrder struct {
	side    *side
	payload []byte
}

func (o walkOrder) owns(s *State, nation world.NationID) bool {
	id, ok := o.side.unit(nation, o.payload)
	u, exists := s.World.Unit(id)
	return ok && exists && u.Owner == nation
}

func (o walkOrder) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := o.side.unit(nation, o.payload)
	u, _ := s.World.Unit(id)
	next := u.Hex.Neighbours()
	return kernel.Accepted, s.World.MoveUnit(id, next[int(o.payload[walkLength-1])%len(next)])
}

func newSide(t *testing.T, config Config) *side {
	t.Helper()
	s := &side{}
	m, err := build(config, func(payload []byte) (order, error) {
		if len(payload) == walkLength && payload[0] == walkMark {
			return walkOrder{s, payload}, nil
		}
		if len(payload) == drillLength && payload[0] == drillMark {
			return drillOrder(payload), nil
		}
		if len(payload) == plantLength && payload[0] == plantMark {
			return plantOrder{s, slices.Sorted(maps.Keys(maps.Collect(config.Content.Units.All()))), payload}, nil
		}
		return decode(payload)
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Match = m
	// Most nations are at war with the player's in its own eyes only, so that its units fight all that they see,
	// and what is hidden about those others does not come back at them. See newPair.
	m.State().atWar = func(nation, other world.NationID) bool {
		switch nation {
		case s.player:
			return !slices.Contains(s.partners, other)
		case s.foe:
			return other == s.player
		}
		both, back := [2]world.NationID{nation, other}, [2]world.NationID{other, nation}
		return s.feud == both || s.feud == back || s.siege == both || s.siege == back
	}
	return s
}

// lost returns how much strength the units of some nations lack, those that are gone not counted.
func (s *side) lost(of func(world.Unit) bool) (lost kernel.Quantity) {
	for u := range s.State().World.Units() {
		if of(u) {
			lost += u.FullStrength - u.Strength
		}
	}
	return lost
}

// planned is a command that a seat sends once a tick has run.
type planned struct {
	tick    kernel.Tick
	seat    kernel.Seat
	payload []byte
	// hidden commands are sent only in the second match, and counted as uses of the named change if accepted.
	hidden bool
	change string
	want   kernel.Result // Waiting means any.
}

type unitPlan struct {
	owner world.NationID
	kind  string
	hex   world.Hex
}

// pair is two matches that the player cannot tell apart.
type pair struct {
	t      *testing.T
	rng    *rand.Rand
	seat   kernel.Seat
	player world.NationID
	seats  map[world.NationID]kernel.Seat
	keys   map[world.NationID]string
	rivals []world.NationID
	target world.NationID // The rival that the commands of the player are about.
	// traders are two other rivals. The first sells to the second in the open market, in both matches.
	traders [2]world.NationID
	kinds   []string
	plain   *side // The first match.
	other   *side // The second one, with the hidden changes.
	units   []unitPlan
	far     []world.Hex
	isFar   map[world.Hex]bool // For lookup only.
	land    []landHex          // See landOf. Nothing before the first use.
	early   []unitPlan         // Units only in the second match, with IDs before those of all others.
	late    []unitPlan         // The same, after all others.
	// scatter moves or removes the units of others that the player cannot see.
	scatter bool
	// rout breaks a few of them, so that they flee. Not in a long run, in which they could flee into sight.
	rout, long bool
	// disband, demoralize, order, instruct and stances do something to the units of others in the second match, once they are
	// there.
	disband, demoralize, order, instruct, stances, weaken, starve bool
	// foe is a rival whose units strike those of the player. All that is different about it is far away.
	foe world.NationID
	// Each of these is for one of the last hiddenChanges alone, see change.
	supplyRNG, loanRNG, aboardRNG, siegeRNG, ordersRNG, warRNG, pactRNG, allyRNG, talksRNG, minorRNG, vassalRNG, voteRNG, fleetRNG, capitalRNG *rand.Rand
	// board puts units of others aboard their ships, also aboard those that the player sees.
	board bool
	// besieged is the province that a rival besieges in the second match only, or 0.
	besieged world.ProvinceID
	// battle is where two rivals fight in the second match only, if they do.
	battle    *world.Hex
	plan      []planned
	sent      map[kernel.CommandID]planned
	used      map[string]bool // The hidden changes that took effect.
	own       int             // Commands of the player that were accepted.
	journaled int             // The most lines that the journal of the player had.
	reacted   bool            // Whether a unit of the player went after another by itself.
	// strikes and ends say whether the player was told of a strike, and of how a unit went.
	strikes, ends bool
	// The player surveys the first of its provinces, and orders and cancels a survey of the second, if it has
	// one. Deposits differ everywhere in the second match but in the first of them.
	surveyed, abandoned world.ProvinceID
	// offered and asked are the technologies that the player offers its target in a treaty, and asks for. Whether
	// the target knows them differs, if it is no secret of others: see learnedByOthers.
	offered, asked string
	// partners have a treaty in force with the player, in both matches.
	partners []world.NationID
	// alliance is about the partner that is an ally too, if there is one.
	alliance alliance
	// attackers are at war with a rival in both matches. In the second they have points and a conference on it.
	attackers []world.NationID
	attacked  world.NationID
	// suitors court the minor nations: the first in both matches, and the second in the second match only.
	suitors []world.NationID
	// lieges are an overlord and its vassal in both matches, and then others for a proposal in the second one.
	lieges []world.NationID
	// voters are the rivals that can vote in a Congress, if there is a vote.
	voters []world.NationID
}

func pick[T any](rng *rand.Rand, list []T) T { return list[rng.IntN(len(list))] }

// newPair makes both matches from one seed.
func newPair(t *testing.T, set *content.Set, seed uint64) *pair {
	t.Helper()
	p := &pair{
		t: t, rng: rand.New(rand.NewPCG(seed, 5)), //nolint:gosec // A repeatable test.
		supplyRNG:  rand.New(rand.NewPCG(seed, 6)),  //nolint:gosec // The same.
		loanRNG:    rand.New(rand.NewPCG(seed, 7)),  //nolint:gosec // The same.
		aboardRNG:  rand.New(rand.NewPCG(seed, 8)),  //nolint:gosec // The same.
		siegeRNG:   rand.New(rand.NewPCG(seed, 9)),  //nolint:gosec // The same.
		ordersRNG:  rand.New(rand.NewPCG(seed, 10)), //nolint:gosec // The same.
		warRNG:     rand.New(rand.NewPCG(seed, 11)), //nolint:gosec // The same.
		pactRNG:    rand.New(rand.NewPCG(seed, 12)), //nolint:gosec // The same.
		allyRNG:    rand.New(rand.NewPCG(seed, 13)), //nolint:gosec // The same.
		talksRNG:   rand.New(rand.NewPCG(seed, 14)), //nolint:gosec // The same.
		minorRNG:   rand.New(rand.NewPCG(seed, 15)), //nolint:gosec // The same.
		vassalRNG:  rand.New(rand.NewPCG(seed, 16)), //nolint:gosec // The same.
		voteRNG:    rand.New(rand.NewPCG(seed, 17)), //nolint:gosec // The same.
		fleetRNG:   rand.New(rand.NewPCG(seed, 18)), //nolint:gosec // The same.
		capitalRNG: rand.New(rand.NewPCG(seed, 19)), //nolint:gosec // The same.
		seats:      map[world.NationID]kernel.Seat{}, keys: map[world.NationID]string{}, isFar: map[world.Hex]bool{},
		sent: map[kernel.CommandID]planned{}, used: map[string]bool{},
	}
	config := Config{Content: set, Seed: make([]byte, 16), Seats: map[kernel.Seat]string{}, Days: pick(p.rng, []int64{0, 7, 14, 30})}
	binary.BigEndian.PutUint64(config.Seed, p.rng.Uint64())
	binary.BigEndian.PutUint64(config.Seed[8:], p.rng.Uint64())
	nations := slices.Collect(maps.Keys(maps.Collect(set.Playable())))
	slices.Sort(nations)
	p.rng.Shuffle(len(nations), func(i, j int) { nations[i], nations[j] = nations[j], nations[i] })
	for i, key := range nations[:kernel.MaxSeats] {
		config.Seats[kernel.Seat(i+1)] = key //nolint:gosec // At most 16.
	}
	for key := range set.Units.All() {
		p.kinds = append(p.kinds, key)
	}
	slices.Sort(p.kinds)
	p.seat = kernel.Seat(p.rng.IntN(kernel.MaxSeats) + 1) //nolint:gosec // At most 16.
	p.plain, p.other = newSide(t, config), newSide(t, config)
	p.player, _ = p.plain.State().Nation(p.seat)
	for seat := kernel.Seat(1); seat <= kernel.MaxSeats; seat++ {
		id, _ := p.plain.State().Nation(seat)
		p.seats[id], p.keys[id] = seat, config.Seats[seat]
		if id != p.player {
			p.rivals = append(p.rivals, id)
		}
	}
	p.target = pick(p.rng, p.rivals)
	p.chooseSurveys()
	p.chooseTechnologies()
	p.signTreaties()
	p.planUnits()
	p.declareWar()
	p.chooseAlly()
	// How well the foe is supplied shows in how hard it strikes, so that is the same in both matches.
	for _, s := range []*side{p.plain, p.other} {
		give(t, s.Match, p.foe, "grain", 1_000_000_000)
		give(t, s.Match, p.foe, "gunpowder", 1_000_000_000)
	}
	// The player can recruit. This comes before the units, because placing them works out the first view.
	p.arm(p.plain, p.player)
	p.arm(p.other, p.player)
	p.hirePlayer()
	p.openMarket()
	p.courtMinors()
	p.callVote()
	p.placeUnits(p.plain, nil, nil)
	p.unite(p.plain)
	p.findFar()
	return p
}

// planUnits chooses units that are in both matches: some of the player, some of others where the player
// sees them, and some anywhere.
func (p *pair) planUnits() {
	near := p.town(p.player).Range(4)
	for range 3 {
		p.units = append(p.units,
			unitPlan{p.player, pick(p.rng, p.kinds), pick(p.rng, near)},
			unitPlan{pick(p.rng, p.rivals), pick(p.rng, p.kinds), pick(p.rng, near)})
	}
	for range 8 {
		p.units = append(p.units, unitPlan{pick(p.rng, p.rivals), pick(p.rng, p.kinds), p.anyHex()})
	}
	p.rng.Shuffle(len(p.units), func(i, j int) { p.units[i], p.units[j] = p.units[j], p.units[i] })
}

// declareWar chooses the foe, one with a unit near those of the player if possible. It is not the nation that the
// player proposes treaties to, which it could not do at war.
func (p *pair) declareWar() {
	stranger := func(id world.NationID) bool {
		return id != p.player && id != p.target && !slices.Contains(p.partners, id)
	}
	p.foe = p.rivals[slices.IndexFunc(p.rivals, stranger)]
	for _, u := range p.units {
		if stranger(u.owner) && u.hex.Distance(p.town(p.player)) <= 4 {
			p.foe = u.owner
			break
		}
	}
	for _, s := range []*side{p.plain, p.other} {
		s.player, s.foe, s.partners = p.player, p.foe, p.partners
	}
}

// startFeud lets two rivals fight far away in the second match. No unit of theirs may be near the player.
func (p *pair) startFeud() {
	calm := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
		return id == p.foe || id == p.alliance.nation ||
			slices.ContainsFunc(p.units, func(u unitPlan) bool { return u.owner == id && !p.isFar[u.hex] })
	})
	if len(calm) < 2 {
		return
	}
	p.rng.Shuffle(len(calm), func(i, j int) { calm[i], calm[j] = calm[j], calm[i] })
	p.other.feud = [2]world.NationID{calm[0], calm[1]}
	at := pick(p.rng, p.far)
	p.battle = &at
	for i := range 4 {
		u := unitPlan{calm[i%2], pick(p.rng, []string{"pikemen", "archers", "lancers"}), at}
		if p.rng.IntN(2) == 0 {
			p.early = append(p.early, u)
		} else {
			p.late = append(p.late, u)
		}
	}
}

func (p *pair) town(nation world.NationID) world.Hex {
	w := p.plain.State().World
	n, _ := w.Nation(nation)
	capital, _ := w.Province(n.Capital)
	town, _ := w.Town(capital.Town)
	return town.Hex
}

func (p *pair) anyHex() world.Hex {
	h, err := world.HexAt(p.rng.IntN(world.Width), p.rng.IntN(world.Height))
	if err != nil {
		p.t.Fatal(err)
	}
	return h
}

func (p *pair) placeUnits(s *side, early, late []unitPlan) {
	p.t.Helper()
	for i, u := range slices.Concat(early, p.units, late) {
		id, err := s.State().World.AddUnit(u.owner, u.kind, u.hex)
		if err != nil {
			p.t.Fatal(err)
		}
		if u.owner == p.player { // It lives through the short run, so that it can take all orders.
			unit, _ := s.State().World.Unit(id)
			if err := s.State().World.SetFullStrength(id, 10*unit.FullStrength); err != nil {
				p.t.Fatal(err)
			}
		}
		if i >= len(early) && i < len(early)+len(p.units) {
			s.units = append(s.units, id)
		}
	}
	p.look(s)
}

// look works out the first view again, after a change to a match that has not run yet.
func (p *pair) look(s *side) {
	p.t.Helper()
	if err := s.vision.Attach(s.State().World, s.State().books()); err != nil {
		p.t.Fatal(err)
	}
}

// findFar lists the hexes that are so far from what the player sees that nothing there can come into sight.
func (p *pair) findFar() {
	distance := make([]int, world.Width*world.Height)
	index := func(h world.Hex) int { return h.Row()*world.Width + h.Col() }
	var queue []world.Hex
	all := make([]world.Hex, 0, len(distance))
	for row := range world.Height {
		for col := range world.Width {
			h, err := world.HexAt(col, row)
			if err != nil {
				p.t.Fatal(err)
			}
			all = append(all, h)
			distance[index(h)] = farAway
			if p.plain.vision.Vision().Level(p.player, h) != vision.Unexplored {
				distance[index(h)] = 0
				queue = append(queue, h)
			}
		}
	}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		for _, next := range h.Neighbours() {
			if d := distance[index(h)] + 1; d < distance[index(next)] {
				distance[index(next)] = d
				queue = append(queue, next)
			}
		}
	}
	for _, h := range all {
		if distance[index(h)] == farAway {
			p.far = append(p.far, h)
			p.isFar[h] = true
		}
	}
	if len(p.far) == 0 {
		p.t.Fatal("the player sees something near every hex")
	}
}

// hiddenChange makes something different in the second match that the player cannot know. It runs before
// the units are placed there. Those that plan commands take effect only if one is accepted.
type hiddenChange struct {
	name  string
	apply func(p *pair)
}

var hiddenChanges = []hiddenChange{
	{"more units", func(p *pair) {
		for range 1 + p.rng.IntN(5) {
			u := unitPlan{pick(p.rng, p.rivals), pick(p.rng, p.kinds), pick(p.rng, p.far)}
			if p.rng.IntN(2) == 0 {
				p.early = append(p.early, u)
			} else {
				p.late = append(p.late, u)
			}
		}
		p.used["more units"] = true
	}},
	{"units elsewhere or gone", func(p *pair) { p.scatter = true }}, // See placeOther.
	{"routs of others", func(p *pair) { p.rout = true }},            // See changeUnits.
	{"units that walk", func(p *pair) {
		for i, u := range p.units {
			if u.owner != p.player && p.isFar[u.hex] {
				for range 1 + p.rng.IntN(maxSteps) {
					// The unit is named by its place in the list until it has an ID.
					p.command("units that walk", p.seats[u.owner], walk(byServerID, uint64(i), p.rng.IntN(6))) //nolint:gosec // Small.
				}
				return
			}
		}
	}},
	{"treasuries and stocks", (*pair).enrich},
	{"empty stores of others", (*pair).impoverish},
	{"people and hunger of others", (*pair).crowd},
	{"roads and ports of others", (*pair).relink},
	{"ships of others", func(p *pair) {
		for range 1 + p.rng.IntN(5) {
			p.late = append(p.late, unitPlan{pick(p.rng, p.rivals), "merchant_ships", pick(p.rng, p.far)})
		}
		p.used["ships of others"] = true
	}},
	{"blockades of others", (*pair).blockade},
	{"relations of others", func(p *pair) {
		for range 1 + p.rng.IntN(5) {
			actor, other := p.twoRivals()
			cause := pick(p.rng, diplomacy.AllCauses())
			if err := p.other.State().Relations.Record(cause, actor, other); err != nil {
				p.t.Fatal(err)
			}
			// Reputations are public, so the same nation did the same in the first match, but to somebody else.
			third := p.rivals[(slices.Index(p.rivals, other)+1)%len(p.rivals)]
			if third == actor {
				third = p.rivals[(slices.Index(p.rivals, other)+2)%len(p.rivals)]
			}
			if err := p.plain.State().Relations.Record(cause, actor, third); err != nil {
				p.t.Fatal(err)
			}
		}
		p.plain.vision.Vision().Update(0) // It looked before this.
		p.used["relations of others"] = true
	}},
	{"treaties of others", func(p *pair) {
		p.secretAgreements()
		a, b := p.twoRivals()
		amount := 1 + p.rng.Int64N(500)
		p.command("treaties of others", p.seats[a], p.pack(proposeTo(p.keys[b], pays(sender, amount, uint32(p.rng.IntN(2))))))
		answer := pick(p.rng, []*pb.Command{acceptFrom(p.keys[a], 1), closeWith(p.keys[a], 1), counterTo(p.keys[a], 1, pays(other, amount, 0))})
		p.commandAt(150, "treaties of others", p.seats[b], p.pack(answer))
	}},
	{"buildings of others", func(p *pair) {
		for range 3 {
			rival := pick(p.rng, p.rivals)
			p.command("buildings of others", p.seats[rival], p.pack(p.building(rival)))
		}
	}},
	{"training of others", func(p *pair) {
		rival := pick(p.rng, p.rivals)
		p.command("training of others", p.seats[rival], p.pack(trainCommand(p.province(rival), uint32(p.rng.IntN(9)), 1)))
	}},
	{"recruitment of others", func(p *pair) {
		for range 3 {
			rival := pick(p.rng, p.rivals)
			if province, ok := p.farProvince(rival); ok {
				p.arm(p.other, rival)
				p.command("recruitment of others", p.seats[rival], p.pack(recruitCommand(province, pick(p.rng, []string{"archers", "pikemen"}))))
			}
		}
	}},
	{"units that others disband", func(p *pair) { p.disband = true }},    // See changeUnits.
	{"morale of others", func(p *pair) { p.demoralize = true }},          // The same.
	{"orders of unseen units", func(p *pair) { p.order = true }},         // The same.
	{"attacks, patrols and guards", func(p *pair) { p.instruct = true }}, // The same.
	{"stances of others", func(p *pair) { p.stances = true }},            // The same.
	{"strength of others", func(p *pair) { p.weaken = true }},            // The same.
	{"battles of others", (*pair).startFeud},                             // Counted in runPair.
	{"offers of others", (*pair).secretOffers},
	{"trades of others", (*pair).secretTrade},
	{"tariffs of others", func(p *pair) {
		for range 3 {
			a, b := p.twoStrangers()
			p.command("tariffs of others", p.seats[a], p.pack(tariffCommand(p.keys[b], uint32(p.rng.IntN(51))))) //nolint:gosec // Small.
		}
	}},
	{"embargoes of others", func(p *pair) {
		a, b := p.twoStrangers()
		p.command("embargoes of others", p.seats[a], p.pack(embargoCommand(p.keys[b], true)))
	}},
	{"surveys of others", func(p *pair) {
		for range 3 {
			rival := pick(p.rng, p.rivals)
			p.command("surveys of others", p.seats[rival], p.pack(prospectCommand(p.province(rival))))
		}
	}},
	{"findings of others", (*pair).findOthers},
	{"unrest of others", (*pair).stir},
	{"new provinces of others", (*pair).reshuffle},
	{"deposits", (*pair).changeDeposits},
	{"deposits of the player", (*pair).changeOwnDeposits},
	{"technologies of others", (*pair).learnedByOthers},
	{"technologies of contacts, swapped", (*pair).swapTechnologies},
	{"research of others", func(p *pair) {
		for range 3 {
			rival := pick(p.rng, p.rivals)
			p.arm(p.other, rival)
			for _, key := range p.openTechs(p.other, rival) {
				if p.rng.IntN(3) == 0 {
					p.command("research of others", p.seats[rival], p.pack(queueResearchCommand(key)))
				}
			}
		}
	}},
	{"technology treaties of others", (*pair).teachOthers},
	{"spies of others", func(p *pair) {
		for range 1 + p.rng.IntN(5) {
			p.hire(p.other, pick(p.rng, p.rivals))
		}
		p.used["spies of others"] = true
	}},
	{"missions of others", (*pair).secretMissions},
	{"counter-spies of others", (*pair).secretGuards},
	{"sabotage of others", (*pair).secretSabotage},
	{"events of others", func(p *pair) {
		// The event of eventContent happens at tick 300 and asks Venice.
		for id, key := range p.keys {
			if key == "venice" && id != p.player && p.keys[p.player] != "ming_china" {
				payload := p.pack(&pb.Command{Intention: &pb.Command_ChooseEvent{
					ChooseEvent: &pb.ChooseEvent{Event: "test_event", Choice: "gift"},
				}})
				p.commandAt(303, "events of others", p.seats[id], payload)
			}
		}
	}},
	// Keep these last, see change. Supply and passengers are in changeUnits.
	{"supply of others", func(p *pair) { p.starve = true }},
	{"loans of others", (*pair).lendSecretly},
	{"passengers of others", func(p *pair) { p.board = true }},
	{"sieges and occupations of others", (*pair).secretSieges},
	{"standing orders of others", (*pair).secretRules},
	{"grudges and truces of others", (*pair).secretGrudges},
	{"pacts, notices and calls of others", (*pair).secretPacts},
	{alliesChange, func(p *pair) { p.alliance.secret = p.alliance.nation != 0 }}, // See uniteOther and planAllies.
	{talksChange, (*pair).planTalks},                                             // See talkSecretly.
	{minorsChange, (*pair).courtSecretly},
	{vassalsChange, (*pair).planVassals}, // See submitSecretly.
	{votesChange, (*pair).voteSecretly},
	{fleetsChange, (*pair).secretFleets}, // Counted in countFleets.
	{"capitals of others", (*pair).relocate},
}

// secretRules gives a rival a reserve and standing orders, of which one trains artisans in its capital. The rival
// is one whose money nothing shows the player.
func (p *pair) secretRules() {
	const change = "standing orders of others"
	quiet := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
		return id == p.foe || id == p.target || slices.Contains(p.traders[:], id) || slices.Contains(p.partners, id)
	})
	if len(quiet) == 0 {
		return
	}
	nation := quiet[p.ordersRNG.IntN(len(quiet))]
	w := p.other.State().World
	n, _ := w.Nation(nation)
	capital, _ := w.Province(n.Capital)
	tick := kernel.Tick(p.ordersRNG.IntN(100))
	p.commandAt(tick, change, p.seats[nation], p.pack(reserveCommand("", 1+p.ordersRNG.Int64N(1_000_000))))
	p.commandAt(tick+1, change, p.seats[nation], p.pack(ruleCommand(0, trainRule(capital.Key, artisanLevel, 1000))))
	// Everybody sees the offers of a rule, so these post none: one has too much of the good to buy more, and the
	// reserve keeps the other from selling. Nobody is shown the road.
	p.commandAt(tick+1, change, p.seats[nation], p.pack(reserveCommand("arms", 1<<40)))
	p.commandAt(tick+1, change, p.seats[nation], p.pack(putCommand(0, buyKind("silk", 5, 1, 1))))
	p.commandAt(tick+1, change, p.seats[nation], p.pack(putCommand(0, sellKind("arms", 5, 9_000_000, 0))))
	p.commandAt(tick+1, change, p.seats[nation], p.pack(putCommand(0, buildKind(capital.Key, step("road", "", 8)))))
	for _, good := range []economy.Asset{"silk", "arms", "lumber"} {
		give(p.t, p.other.Match, nation, good, 1_000_000)
	}
	// Another quiet one proposes an embassy, which a rule accepts. The rule about calls leaves them, because joining and
	// refusing show in the public wars and reputations.
	if i := slices.IndexFunc(quiet, func(id world.NationID) bool { return id != nation }); i >= 0 {
		envoy := quiet[i]
		p.commandAt(tick+1, change, p.seats[nation], p.pack(putCommand(0, proposalsKind(p.keys[envoy], accepts, -200, embassyKind))))
		p.commandAt(tick+1, change, p.seats[envoy], p.pack(proposeTo(p.keys[nation], embassyTerm(24))))
	}
	p.commandAt(tick+1, change, p.seats[nation], p.pack(putCommand(0, callsKind("", leaves, 200, false))))
	p.secretArmies(nation, tick+1)
}

// ruleSigned reports whether a rule of a rival has accepted a proposal.
func (p *pair) ruleSigned() bool {
	return slices.ContainsFunc(p.rivals, func(id world.NationID) bool {
		return slices.ContainsFunc(p.other.State().Standing.Rules(id), func(e orders.Entry) bool {
			return e.Rule.Kind() == orders.KindAnswerProposals && e.Outcome == orders.Done
		})
	})
}

// secretArmies gives a rival rules about recruits, stances and retreats in a province far away from all that the
// player sees, and one of the two that fight there a rule to fall back, if it cannot come into sight by that.
func (p *pair) secretArmies(nation world.NationID, tick kernel.Tick) {
	const change = "standing orders of others"
	w := p.other.State().World
	for x := range w.Provinces() {
		town, _ := w.Town(x.Town)
		if x.Owner != nation || !p.isFar[town.Hex] {
			continue
		}
		for _, rule := range []*pb.PutRule{
			recruitKind(x.Key, "archers", 1+p.ordersRNG.Uint32N(3)),
			stanceKind(provinceScope(x.Key), pb.Stance_STANCE_AGGRESSIVE), fallBackKind(provinceScope(x.Key), 0),
		} {
			p.commandAt(tick, change, p.seats[nation], p.pack(putCommand(0, rule)))
		}
		break
	}
	if p.battle != nil && !p.long && !slices.ContainsFunc(p.battle.Range(fleeing), func(h world.Hex) bool { return !p.isFar[h] }) {
		p.commandAt(tick, change, p.seats[p.other.feud[0]], p.pack(putCommand(0, fallBackKind(landScope(), 90))))
	}
}

// lendSecretly gives two rivals a loan, which is repaid, and a subsidy that cannot be paid.
func (p *pair) lendSecretly() {
	i := p.loanRNG.IntN(len(p.rivals))
	a, b := p.rivals[i], p.rivals[(i+1+p.loanRNG.IntN(len(p.rivals)-1))%len(p.rivals)]
	s := p.other.State()
	give(p.t, p.other.Match, a, economy.Money, 1000)
	amount := kernel.Quantity(1 + p.loanRNG.IntN(1000))
	number, err := s.Treaties.Propose(0, s.Ledger, a, b, []diplomacy.Term{
		diplomacy.NewLoan(diplomacy.Proposer, amount, 2*amount, 1, 1+p.loanRNG.Int64N(2)),
		diplomacy.NewSubsidy(diplomacy.Recipient, "grain", 1<<50, 1, 1),
	})
	if err == nil {
		err = s.Treaties.Accept(0, s.Ledger, s.Relations, b, a, number)
	}
	switch {
	case errors.Is(err, diplomacy.ErrLimit) || errors.Is(err, diplomacy.ErrCannotPay):
		return
	case err != nil:
		p.t.Fatal(err)
	}
	p.used["loans of others"] = true
}

// secretSieges occupies towns of others far from all that the player sees, and lays a siege to one. The nations
// have no unit near the player, and no part in what the player trades, so that nothing of theirs can show.
func (p *pair) secretSieges() {
	calm := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
		return id == p.foe || id == p.target || slices.Contains(p.traders[:], id) || slices.Contains(p.partners, id) ||
			slices.ContainsFunc(p.units, func(u unitPlan) bool { return u.owner == id && !p.isFar[u.hex] })
	})
	if len(calm) < 2 {
		return
	}
	p.siegeRNG.Shuffle(len(calm), func(i, j int) { calm[i], calm[j] = calm[j], calm[i] })
	besieger, victim := calm[0], calm[1]
	w := p.other.State().World
	var towns []world.ProvinceID // Those of the victim that are far away and not its capital.
	n, _ := w.Nation(victim)
	for x := range w.Provinces() {
		if town, _ := w.Town(x.Town); x.Owner == victim && x.ID != n.Capital && p.isFar[town.Hex] {
			towns = append(towns, x.ID)
		}
	}
	if len(towns) == 0 {
		return
	}
	p.siegeRNG.Shuffle(len(towns), func(i, j int) { towns[i], towns[j] = towns[j], towns[i] })
	p.besieged, p.other.siege = towns[0], [2]world.NationID{besieger, victim}
	x, _ := w.Province(p.besieged)
	town, _ := w.Town(x.Town)
	p.late = append(p.late, unitPlan{besieger, "pikemen", town.Hex})
	for _, id := range towns[1:min(len(towns), 3)] {
		if err := w.Occupy(id, besieger, 0); err != nil {
			p.t.Fatal(err)
		}
	}
}

// sameWars declares the wars of both matches. Wars are public, so both have the same ones, and only the battles,
// sieges and occupations out of sight differ.
func (p *pair) sameWars() {
	p.plain.feud, p.plain.siege = p.other.feud, p.other.siege
	for _, s := range []*side{p.plain, p.other} {
		for _, both := range [][2]world.NationID{{p.player, p.foe}, s.feud, s.siege} {
			if both[0] == 0 {
				continue
			}
			if err := s.State().Wars.Declare(0, both[0], both[1], true); err != nil && !errors.Is(err, diplomacy.ErrAtWar) {
				p.t.Fatal(err)
			}
		}
		for _, attacker := range p.attackers {
			if err := s.State().Wars.Declare(0, attacker, p.attacked, true); err != nil {
				p.t.Fatal(err)
			}
		}
		s.State().Market.Touch() // As a declaration does: war closes trade.
	}
}

// secretGrudges gives rivals truces and causes for war of their own, which nobody else is told.
func (p *pair) secretGrudges() {
	s := p.other.State()
	provinces := slices.Collect(s.World.Provinces())
	for range 1 + p.warRNG.IntN(6) {
		i := p.warRNG.IntN(len(p.rivals))
		a, b := p.rivals[i], p.rivals[(i+1+p.warRNG.IntN(len(p.rivals)-1))%len(p.rivals)]
		switch p.warRNG.IntN(3) {
		case 0:
			s.Wars.Wronged(0, a, b)
		case 1:
			s.Wars.Conquered(a, b, pick(p.warRNG, provinces).ID)
		default: // A war that is over leaves only its truce. The wars of both matches must not have one.
			pairs := [][2]world.NationID{p.other.feud, p.other.siege}
			if slices.Contains(pairs, [2]world.NationID{a, b}) || slices.Contains(pairs, [2]world.NationID{b, a}) ||
				s.Wars.MayDeclare(0, a, b) != nil {
				continue
			}
			if err := s.Wars.Declare(0, a, b, false); err != nil {
				p.t.Fatal(err)
			}
			if err := s.Wars.End(0, a, b); err != nil {
				p.t.Fatal(err)
			}
		}
		p.used["grudges and truces of others"] = true
	}
}

// secretPacts gives rivals pacts, notices of war to each other, and calls to arms, also one against the player. No
// notice is over before the pair is. The foe is in no alliance: how well it is supplied shows in how hard it strikes,
// as anti-cheat.md says. Nor is a nation with units that march near the player: see [pair.marchesNear].
func (p *pair) secretPacts() {
	s, done := p.other.State(), false
	sign := func(a, b world.NationID, level diplomacy.PactLevel) bool {
		if level == diplomacy.PactAlliance && (p.marchesNear(a) || p.marchesNear(b)) {
			return false
		}
		for _, fighting := range [][2]world.NationID{p.other.feud, p.other.siege} {
			if slices.Contains(fighting[:], a) && slices.Contains(fighting[:], b) {
				return false // They will be at war.
			}
		}
		number, err := s.Treaties.Propose(0, s.Ledger, a, b, []diplomacy.Term{diplomacy.NewPact(level, 720)})
		if errors.Is(err, diplomacy.ErrDuplicate) {
			return false
		}
		if err == nil {
			err = s.accept(0, b, a, number)
		}
		if err != nil {
			p.t.Fatal(err)
		}
		done = true
		return true
	}
	quiet := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool { return id == p.foe })
	for range 1 + p.pactRNG.IntN(4) {
		i := p.pactRNG.IntN(len(quiet))
		a, b := quiet[i], quiet[(i+1+p.pactRNG.IntN(len(quiet)-1))%len(quiet)]
		switch p.pactRNG.IntN(3) {
		case 0:
			sign(a, b, diplomacy.PactAlliance)
		case 1:
			if s.Wars.MayDeclare(0, a, b) != nil || !sign(a, b, diplomacy.PactNonAggression) {
				continue
			}
			if err := s.openWar(0, a, b, 0); err != nil {
				p.t.Fatal(err)
			}
		default:
			if sign(p.foe, a, diplomacy.PactDefensive) {
				s.Duties.Call(0, p.foe, a, p.player, true)
			}
		}
	}
	if done {
		p.used["pacts, notices and calls of others"] = true
	}
}

const talksChange = "points and conferences of others"

// planTalks chooses rivals that will be at war with another in both matches, see sameWars. Neither side has to do with
// the player, nor a war, a pact or a notice of its own, which would not fit.
func (p *pair) planTalks() {
	s := p.other.State()
	busy := slices.Concat(p.partners, p.traders[:], p.other.feud[:], p.other.siege[:], []world.NationID{p.foe, p.target})
	free := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
		return slices.Contains(busy, id) || len(s.Treaties.Bonds(id))+len(s.Duties.Notices(id)) > 0
	})
	p.talksRNG.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	if len(free) < 3 {
		return
	}
	p.attacked = free[0]
	for _, attacker := range free[1 : 2+p.talksRNG.IntN(2)] {
		if s.Wars.MayDeclare(0, attacker, p.attacked) == nil { // Not with a truce of secretGrudges.
			p.attackers = append(p.attackers, attacker)
		}
	}
}

// talkSecretly gives the attackers points in the second match, and a conference that is open or refused. It does not end
// during the pair: what it settles is public.
func (p *pair) talkSecretly() {
	if len(p.attackers) == 0 {
		return
	}
	s, enemy := p.other.State(), p.attacked
	for _, attacker := range p.attackers {
		for range 20 + p.talksRNG.IntN(60) {
			s.Wars.Felled(attacker, enemy, 1)
		}
		s.Wars.Felled(enemy, attacker, kernel.Quantity(p.talksRNG.Int64N(1_000_000)))
	}
	from := s.Conferences.OpenFrom(s.Wars, p.attackers[0], enemy)
	if err := s.Conferences.Open(from, s.Wars, p.attackers[0], enemy); err != nil {
		p.t.Fatal(err)
	}
	p.used[talksChange] = true
	if p.talksRNG.IntN(4) == 0 {
		if err := s.Conferences.Close(from, enemy, true); err != nil {
			p.t.Fatal(err)
		}
		return
	}
	n, _ := s.World.Nation(enemy)
	for _, attacker := range p.attackers {
		demands := diplomacy.Demands{Money: kernel.Quantity(p.talksRNG.Int64N(1_000_000))}
		for x := range s.World.Provinces() {
			if x.Owner == enemy && x.ID != n.Capital && len(demands.Provinces) == 0 {
				demands.Provinces = append(demands.Provinces, x.ID)
			}
		}
		err := s.Conferences.Demand(from, s.World, s.Wars, attacker, enemy, demands)
		if err != nil && !errors.Is(err, diplomacy.ErrDemands) {
			p.t.Fatal(err)
		}
	}
}

const minorsChange = "favour, subsidies, garrisons and stocks of minor nations"

// courtMinors lets a rival court all minor nations in both matches, so that the player is behind somebody.
func (p *pair) courtMinors() {
	quiet := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
		return id == p.foe || id == p.target || slices.Contains(p.traders[:], id) || slices.Contains(p.partners, id)
	})
	if len(quiet) < 2 {
		return
	}
	p.minorRNG.Shuffle(len(quiet), func(i, j int) { quiet[i], quiet[j] = quiet[j], quiet[i] })
	p.suitors = quiet[:2]
	p.court(p.plain.Match, p.suitors[0], 50, 1)
	p.court(p.other.Match, p.suitors[0], 50, 1)
}

func (p *pair) court(m *Match, suitor world.NationID, ducats int64, hours int) {
	s := m.State()
	give(p.t, m, suitor, economy.Money, 1_000_000_000)
	s.Courts.Introduce(func(nation world.NationID, id world.ProvinceID) (world.NationID, bool) {
		province, _ := s.World.Province(id)
		return province.Owner, nation == suitor // Nobody can court whom it has not met.
	})
	for n := range s.World.Minors() {
		if err := s.Courts.SetSubsidy(suitor, n.ID, ducats); err != nil {
			p.t.Fatal(err)
		}
	}
	for range hours {
		if err := s.Courts.Hour(s.Ledger, s.Wars.AtWar); err != nil {
			p.t.Fatal(err)
		}
	}
}

// courtSecretly has another rival court all minor nations better in the second match, where they also have other units
// and goods. The player is still behind the best suitor, which is all that it may know. The goods are none that minor
// nations sell, because everybody who knows a nation sees its offers.
func (p *pair) courtSecretly() {
	if len(p.suitors) == 0 {
		return
	}
	p.court(p.other.Match, p.suitors[1], 50*(1+p.minorRNG.Int64N(4)), 1+p.minorRNG.IntN(20))
	for n := range p.other.State().World.Minors() {
		p.late = append(p.late, unitPlan{n.ID, "pikemen", pick(p.minorRNG, p.far)})
		give(p.t, p.other.Match, n.ID, "gunpowder", 1+kernel.Quantity(p.minorRNG.Int64N(1_000_000)))
	}
	p.used[minorsChange] = true
}

const vassalsChange = "tributes and proposals of vassals"

// planVassals chooses rivals that have nothing to do with the player, nor any pact or duty that a vassalage could end.
func (p *pair) planVassals() {
	busy := slices.Concat(p.partners, p.traders[:], p.other.feud[:], p.other.siege[:], p.attackers,
		[]world.NationID{p.foe, p.target, p.attacked, p.alliance.nation})
	free := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool {
		s := p.other.State()
		return slices.Contains(busy, id) || len(s.Treaties.Bonds(id))+len(s.Duties.Notices(id))+len(s.Duties.Calls(id)) > 0
	})
	p.vassalRNG.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	p.lieges = free
}

// submitSecretly makes a rival the vassal of another in both matches, because everybody knows that. In the second match
// it pays a tribute, there is a proposal to annex it, and others propose a vassalage.
func (p *pair) submitSecretly() {
	free := p.lieges
	if len(free) < 2 {
		return
	}
	overlord, vassal := free[0], free[1]
	propose := func(s *State, tick kernel.Tick, from, to world.NationID, term diplomacy.Term) uint32 {
		number, err := s.Treaties.Propose(tick, s.Ledger, from, to, []diplomacy.Term{term})
		if err != nil {
			p.t.Fatal(err)
		}
		return number
	}
	for s, tribute := range map[*side]int64{p.plain: 0, p.other: 1 + p.vassalRNG.Int64N(30)} { // They do not touch.
		number := propose(s.State(), 0, overlord, vassal, &diplomacy.Vassalage{Vassal: diplomacy.Recipient, Tribute: tribute})
		if err := s.State().accept(0, vassal, overlord, number); err != nil {
			p.t.Fatal(err)
		}
	}
	s := p.other.State()
	if len(free) > 3 {
		term := &diplomacy.Vassalage{Vassal: diplomacy.Recipient, Tribute: p.vassalRNG.Int64N(31)}
		// Not as the first proposal, which another change may sign. That would be public.
		if err := s.closeProposal(0, free[2], free[3], propose(s, 0, free[2], free[3], term)); err != nil {
			p.t.Fatal(err)
		}
		propose(s, 0, free[2], free[3], term)
	}
	propose(s, s.Treaties.Vassals()[0].Annexable, overlord, vassal, &diplomacy.Annexation{Vassal: diplomacy.Recipient})
	if err := s.Treaties.Levy(s.Ledger, func(world.NationID) kernel.Quantity { return 1000 * kernel.One }); err != nil {
		p.t.Fatal(err)
	}
	p.used[vassalsChange] = true
}

const votesChange = "the votes of others in a Congress"

// callVote brings a resolution of one rival against another to a vote in both matches, because everybody knows that. In some
// pairs there is none, so that the player can propose something. The result, which is public, comes long after the pair.
func (p *pair) callVote() {
	if p.voteRNG.IntN(4) == 0 {
		return
	}
	p.voters = slices.Clone(p.rivals)
	p.voteRNG.Shuffle(len(p.voters), func(i, j int) { p.voters[i], p.voters[j] = p.voters[j], p.voters[i] })
	r := diplomacy.Resolution{Kind: diplomacy.EmbargoResolution, Proposer: p.voters[0], Target: p.voters[1]}
	p.voters = p.voters[2:]
	for _, s := range []*State{p.plain.State(), p.other.State()} {
		_, vote, _ := s.Congress.Session(1)
		if err := s.Congress.Propose(1, r); err != nil {
			p.t.Fatal(err)
		}
		s.Congress.Run(vote, s.Relations, s.delegates())
	}
}

// voteSecretly has other rivals vote in the second match.
func (p *pair) voteSecretly() {
	if len(p.voters) == 0 {
		return
	}
	for _, rival := range p.voters[:1+p.voteRNG.IntN(len(p.voters))] {
		if err := p.other.State().Congress.Cast(1, 1, rival, p.voteRNG.IntN(2) == 0); err != nil {
			p.t.Fatal(err)
		}
	}
	p.used[votesChange] = true
}

// planCongress lets the player vote, or propose something if there is no vote, and try what it may not.
func (p *pair) planCongress() {
	send := func(tick kernel.Tick, want kernel.Result, command *pb.Command) {
		p.plan = append(p.plan, planned{tick: tick, seat: p.seat, payload: p.pack(command), want: want})
	}
	const refused = kernel.InvalidTarget
	send(20, refused, resolutionOn(claims, "", p.province(p.target)))
	send(21, refused, resolutionOn(claims, "", "atlantis"))
	send(22, refused, resolutionOn(embargoes, "atlantis", ""))
	send(23, refused, resolutionOn(embargoes, minorNation(p.t, p.plain.Match).Key, ""))
	if len(p.voters) > 0 {
		send(24, kernel.Accepted, voteCommand(1, true))
		send(25, kernel.NotAble, withdrawCommand())
		return
	}
	send(24, kernel.NotAble, voteCommand(1, true))
	send(25, kernel.Accepted, resolutionOn(condemns, p.keys[p.target], ""))
}

// stir gives provinces of others, far from all that the player sees, some unrest.
func (p *pair) stir() {
	for range 3 {
		if id, ok := p.farID(pick(p.rng, p.rivals)); ok {
			s := p.other.State()
			p.used["unrest of others"] = s.Economy.SetUnrest(s.World, id, 1+p.rng.IntN(99)) || p.used["unrest of others"]
		}
	}
}

// reshuffle passes a far province from one rival to another, which also changes the load of both.
func (p *pair) reshuffle() {
	a, b := p.twoRivals()
	id, ok := p.farID(a)
	if !ok || b == p.alliance.nation { // The player sees what its ally gets.
		return
	}
	if n, _ := p.other.State().World.Nation(a); n.Capital == id {
		return
	}
	if err := p.other.State().Cede(id, b, 1); err != nil {
		p.t.Fatal(err)
	}
	p.used["new provinces of others"] = true
}

// farID is farProvince by its ID.
func (p *pair) farID(owner world.NationID) (world.ProvinceID, bool) {
	key, ok := p.farProvince(owner)
	for x := range p.plain.State().World.Provinces() {
		if ok && x.Key == key {
			return x.ID, true
		}
	}
	return 0, false
}

// signTreaties gives the player two partners in both matches, for longer than any of them runs.
func (p *pair) signTreaties() {
	a, b := p.twoRivals()
	p.partners = []world.NationID{a, b}
	for _, s := range []*State{p.plain.State(), p.other.State()} {
		for _, partner := range p.partners {
			number, err := s.Treaties.Propose(0, s.Ledger, partner, p.player, []diplomacy.Term{
				&diplomacy.Payment{Payer: diplomacy.Proposer, Asset: economy.Money, Amount: 1, Hours: 24},
			})
			if err != nil {
				p.t.Fatal(err)
			}
			if err := s.Treaties.Accept(0, s.Ledger, s.Relations, p.player, partner, number); err != nil {
				p.t.Fatal(err)
			}
		}
		s.Tech.Meet(s.World, s.Economy, s.Treaties)
	}
}

// touches reports whether a nation is a partner or neighbour of the player, so that what it knows can give the
// player a discount.
func (p *pair) touches(nation world.NationID) bool {
	if slices.Contains(p.partners, nation) {
		return true
	}
	s := p.plain.State()
	for x := range s.World.Provinces() {
		if x.Owner != p.player {
			continue
		}
		for _, id := range s.Economy.LandNeighbours(x.ID) {
			if next, _ := s.World.Province(id); next.Owner == nation {
				return true
			}
		}
	}
	return false
}

// openTechs returns the technologies that a nation could learn at the start. It leaves out those that change
// the speed of units, because the player may see units of others walk.
func (p *pair) openTechs(s *side, nation world.NationID) []string {
	var keys []string
	for key, x := range s.State().World.Content().Techs.All() {
		fast := slices.ContainsFunc(x.Effects, func(e content.TechEffect) bool { return e.Stat == content.StatSpeed })
		if ref := content.TechRef(key); !fast && s.State().Tech.Available(0, ref) && s.State().Tech.CanLearn(nation, ref) {
			keys = append(keys, key)
		}
	}
	return keys
}

func (p *pair) learn(s *side, nation world.NationID, key string) {
	if err := s.State().Tech.Learn(0, nation, content.TechRef(key)); err != nil {
		p.t.Fatal(err)
	}
}

// chooseTechnologies chooses what the player trades with its target.
func (p *pair) chooseTechnologies() {
	for _, key := range p.openTechs(p.plain, p.target) {
		if p.plain.State().Tech.Knows(p.player, content.TechRef(key)) {
			p.offered = key
		}
	}
	if theirs := p.openTechs(p.plain, p.player); len(theirs) > 0 {
		p.asked = pick(p.rng, theirs)
	}
}

// learnedByOthers teaches others. What the player does not know itself, only those learn that are no
// partners or neighbours: the discount would change, and it is the one thing that the player may notice.
func (p *pair) learnedByOthers() {
	hidden := func(nation world.NationID, key string) bool {
		return !p.touches(nation) || p.other.State().Tech.Knows(p.player, content.TechRef(key))
	}
	teach := func(nation world.NationID, key string) {
		if key != "" && slices.Contains(p.openTechs(p.other, nation), key) && hidden(nation, key) {
			p.learn(p.other, nation, key)
			p.used["technologies of others"] = true
		}
	}
	teach(p.target, p.offered)
	teach(p.target, p.asked)
	for range 5 {
		rival := pick(p.rng, p.rivals)
		if keys := p.openTechs(p.other, rival); len(keys) > 0 {
			teach(rival, pick(p.rng, keys))
		}
	}
}

// swapTechnologies teaches a technology to another partner or neighbour of the player in each match, so that the discount
// is the same.
func (p *pair) swapTechnologies() {
	near := slices.DeleteFunc(slices.Clone(p.rivals), func(n world.NationID) bool { return !p.touches(n) })
	p.rng.Shuffle(len(near), func(i, j int) { near[i], near[j] = near[j], near[i] })
	// The technologies that a nation can learn in both matches.
	open := func(n world.NationID) []string {
		theirs := p.openTechs(p.other, n)
		return slices.DeleteFunc(p.openTechs(p.plain, n), func(key string) bool { return !slices.Contains(theirs, key) })
	}
	for i, a := range near {
		for _, b := range near[i+1:] {
			keys, theirs := open(a), open(b)
			keys = slices.DeleteFunc(keys, func(key string) bool { return !slices.Contains(theirs, key) })
			if len(keys) > 0 {
				key := pick(p.rng, keys)
				p.learn(p.plain, a, key)
				p.learn(p.other, b, key)
				p.used["technologies of contacts, swapped"] = true
				return
			}
		}
	}
}

// teachOthers plans that a rival teaches another one that is no partner or neighbour of the player.
func (p *pair) teachOthers() {
	for range 10 {
		a, b := p.twoRivals()
		if p.touches(b) {
			continue
		}
		for _, key := range p.openTechs(p.other, b) {
			if p.other.State().Tech.Knows(a, content.TechRef(key)) {
				// The number of the proposal is 1, or 2 after another treaty of the two, which is as good.
				p.command("technology treaties of others", p.seats[a], p.pack(proposeTo(p.keys[b], teaches(sender, key))))
				p.commandAt(150, "technology treaties of others", p.seats[b], p.pack(acceptFrom(p.keys[a], 1)))
				return
			}
		}
	}
}

func (p *pair) twoRivals() (a, b world.NationID) {
	order := p.rng.Perm(len(p.rivals))
	return p.rivals[order[0]], p.rivals[order[1]]
}

// command plans a command that only the second match gets, in the first ticks.
func (p *pair) command(change string, seat kernel.Seat, payload []byte) {
	p.commandAt(kernel.Tick(p.rng.IntN(100)), change, seat, payload)
}

func (p *pair) commandAt(tick kernel.Tick, change string, seat kernel.Seat, payload []byte) {
	p.plan = append(p.plan, planned{tick: tick, seat: seat, payload: payload, hidden: true, change: change})
}

func (p *pair) pack(command *pb.Command) []byte {
	payload, err := proto.Marshal(command)
	if err != nil {
		p.t.Fatal(err)
	}
	return payload
}

// province returns the key of a province of a nation.
func (p *pair) province(owner world.NationID) string {
	var keys []string
	for x := range p.plain.State().World.Provinces() {
		if x.Owner == owner {
			keys = append(keys, x.Key)
		}
	}
	return pick(p.rng, keys)
}

// farProvince returns the key of a province of a nation whose town is far from all that the player sees, so
// that a new unit there stays hidden, and whether there is one.
func (p *pair) farProvince(owner world.NationID) (string, bool) {
	var keys []string
	w := p.plain.State().World
	for x := range w.Provinces() {
		if town, _ := w.Town(x.Town); x.Owner == owner && p.isFar[town.Hex] {
			keys = append(keys, x.Key)
		}
	}
	if len(keys) == 0 {
		return "", false
	}
	return pick(p.rng, keys), true
}

// arm gives a nation what it needs to recruit some units, and for research.
func (p *pair) arm(s *side, nation world.NationID) {
	for _, asset := range []economy.Asset{economy.Money, "arms", "lumber", "paper"} {
		if err := s.State().Ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(nation), Asset: asset, Amount: 300_000, Reason: economy.Endowment,
		}); err != nil {
			p.t.Fatal(err)
		}
	}
}

// openMarket posts the same offers in both matches: one of the player that nobody takes, one of the target for
// the player, and two of the traders, who trade in the first economy tick. Hidden changes keep away from what
// these offers depend on, because everyone sees what comes of them: see gameplay.md.
func (p *pair) openMarket() {
	others := slices.DeleteFunc(slices.Clone(p.rivals), func(id world.NationID) bool { return id == p.target })
	p.rng.Shuffle(len(others), func(i, j int) { others[i], others[j] = others[j], others[i] })
	p.traders = [2]world.NationID(others[:2])
	units, price := 1+p.rng.Int64N(9), 500+p.rng.Int64N(500)
	for _, s := range []*side{p.plain, p.other} {
		// Public prices tell what the traders pay, so in both matches they can buy from the same minor nations.
		s.State().Courts.Introduce(func(nation world.NationID, id world.ProvinceID) (world.NationID, bool) {
			province, _ := s.State().World.Province(id)
			return province.Owner, slices.Contains(p.traders[:], nation)
		})
		p.offer(s, p.player, trade.Sell, "timber", 1, 10_000_000)
		p.offer(s, p.target, trade.Sell, "silk", 5, price)
		p.offer(s, p.traders[0], trade.Sell, "wool", units, price)
		p.offer(s, p.traders[1], trade.Buy, "wool", 1+units/2, 2*price)
	}
}

// offer posts an offer before the first tick, and gives the nation what it needs for that.
func (p *pair) offer(s *side, nation world.NationID, kind trade.Side, good economy.Asset, units, price int64, partners ...world.NationID) {
	p.t.Helper()
	endowment := economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(nation), Asset: good, Amount: kernel.Quantity(units) * kernel.One, Reason: economy.Endowment,
	}
	if kind == trade.Buy {
		endowment.Asset, endowment.Amount = economy.Money, kernel.Quantity(units*price)
	}
	if err := s.State().Ledger.Move(endowment); err != nil {
		p.t.Fatal(err)
	}
	result, err := s.State().Market.Post(s.State().tradeMatch(), 0, nation, trade.Terms{
		Side: kind, Good: good, Quantity: kernel.Quantity(units) * kernel.One, Price: price, Partners: partners,
	})
	if result != kernel.Accepted || err != nil {
		p.t.Fatalf("offer: %d, %v", result, err)
	}
}

// secretOffers posts offers of others in the second match that the player may not take part in.
func (p *pair) secretOffers() {
	for range 1 + p.rng.IntN(4) {
		a, b := p.twoRivals()
		kind, price := trade.Sell, int64(9_000_000) // Nobody takes these.
		if p.rng.IntN(2) == 0 {
			kind, price = trade.Buy, 1
		}
		p.offer(p.other, a, kind, pick(p.rng, []economy.Asset{"timber", "silk", "wool", "grain"}), 1+p.rng.Int64N(9), price, b)
	}
	p.used["offers of others"] = true
}

// secretTrade lets two others trade. The player has no part in it.
func (p *pair) secretTrade() {
	seller, buyer := p.twoRivals()
	for asset, nation := range map[economy.Asset]world.NationID{"grain": seller, economy.Money: buyer} {
		if err := p.other.State().Ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(nation), Asset: asset, Amount: 300_000, Reason: economy.Endowment,
		}); err != nil {
			p.t.Fatal(err)
		}
	}
	p.command("trades of others", p.seats[seller], p.pack(postCommand(sells, "grain", 1+p.rng.Int64N(9), 100, p.keys[buyer])))
	p.command("trades of others", p.seats[buyer], p.pack(postCommand(buys, "grain", 1+p.rng.Int64N(9), 1000, p.keys[seller])))
}

// twoStrangers returns two rivals that are not the traders, whose terms show in public prices.
func (p *pair) twoStrangers() (a, b world.NationID) {
	for {
		if a, b = p.twoRivals(); !slices.Contains(p.traders[:], a) || !slices.Contains(p.traders[:], b) {
			return a, b
		}
	}
}

// secretAgreements gives two rivals an embassy, a trade agreement and an embargo on a third. None of them may
// close trade between the traders. It draws from a source of its own, so that all else is chosen as before.
func (p *pair) secretAgreements() {
	rng := rand.New(rand.NewPCG(uint64(p.seats[p.target])<<32|uint64(p.seats[p.traders[0]]), 6)) //nolint:gosec // A repeatable test.
	trader := func(n world.NationID) bool { return slices.Contains(p.traders[:], n) }
	var a, b, target world.NationID
	for a == 0 || trader(a) && trader(b) || trader(target) && (trader(a) || trader(b)) {
		order := rng.Perm(len(p.rivals))
		a, b, target = p.rivals[order[0]], p.rivals[order[1]], p.rivals[order[2]]
	}
	s := p.other.State()
	number, err := s.Treaties.Propose(0, s.Ledger, a, b, []diplomacy.Term{
		diplomacy.NewEmbassy(720), diplomacy.NewTrade(720), diplomacy.NewEmbargo(true, true, target, 720),
	})
	if err == nil {
		err = s.Treaties.Accept(0, s.Ledger, s.Relations, b, a, number)
	}
	if err != nil {
		p.t.Fatal(err)
	}
}

// building orders a building that often is possible.
func (p *pair) building(owner world.NationID) *pb.Command {
	kind := pick(p.rng, [][2]string{{"grain_farm", "grain"}, {"port", ""}, {"logging_camp", "timber"}, {"pasture", "livestock"}, {"grain_farm", "grain"}})
	return queueCommand(p.province(owner), kind[0], kind[1])
}

// placeOther places the units of the second match, some of those that the player cannot see elsewhere.
func (p *pair) placeOther() {
	if ally := p.alliance.nation; ally != 0 { // The player sees all units of its ally.
		shown := func(u unitPlan) bool { return u.owner == ally }
		p.early, p.late = slices.DeleteFunc(p.early, shown), slices.DeleteFunc(p.late, shown)
	}
	p.placeUnits(p.other, p.early, p.late)
	defer p.changeUnits()
	if !p.scatter {
		return
	}
	w := p.other.State().World
	for i, u := range p.units {
		if u.owner == p.player || !p.isFar[u.hex] {
			continue
		}
		var err error
		if p.rng.IntN(2) == 0 {
			err = w.MoveUnit(p.other.units[i], pick(p.rng, p.far))
		} else {
			err = w.RemoveUnit(p.other.units[i])
		}
		if err != nil {
			p.t.Fatal(err)
		}
		p.used["units elsewhere or gone"] = true
	}
	p.look(p.other)
}

// changeUnits plans that others disband some units that the player cannot see, and changes the morale of the
// units of others that the player cannot see, and of those of its partners.
func (p *pair) changeUnits() {
	w := p.other.State().World
	if p.order {
		p.orderUnseen("orders of unseen units", func(id uint64, h world.Hex) []*pb.Command {
			commands := []*pb.Command{marchCommand(pick(p.rng, h.Range(maxSteps)), id)}
			if p.rng.IntN(3) == 0 {
				commands = append(commands, stopCommand(id))
			}
			return commands
		})
	}
	if p.instruct {
		p.orderUnseen("attacks, patrols and guards", func(id uint64, h world.Hex) []*pb.Command {
			return []*pb.Command{pick(p.rng, []*pb.Command{
				chargeCommand(pick(p.rng, h.Range(maxSteps)), id), guardCommand(pick(p.rng, h.Range(maxSteps)), id),
				patrolCommand([]world.Hex{pick(p.rng, h.Range(maxSteps))}, id), stanceCommand(pb.Stance_STANCE_AGGRESSIVE, id),
			})}
		})
	}
	if p.stances { // Also of those that the player sees.
		for u := range w.Units() {
			if u.Owner != p.player && (u.Owner != p.foe || p.isFar[u.Hex]) {
				p.other.State().Military.SetStance(u, pick(p.rng, []world.Stance{world.HoldStance, world.AggressiveStance}))
				p.used["stances of others"] = true
			}
		}
	}
	if p.disband {
		hidden := slices.DeleteFunc(slices.Collect(w.Units()), func(u world.Unit) bool {
			return !p.isFar[u.Hex] || p.seats[u.Owner] == 0 // Minor nations give no orders.
		})
		if len(hidden) > 0 { // The view of one rival is enough, because views take long to make.
			rival := pick(p.rng, hidden).Owner
			view, _ := p.other.View(p.seats[rival])
			for _, u := range view.GetUnits() {
				h, err := world.HexAt(int(u.GetColumn()), int(u.GetRow()))
				if err != nil {
					p.t.Fatal(err)
				}
				if u.GetOwner() == p.keys[rival] && p.isFar[h] {
					p.command("units that others disband", p.seats[rival], p.pack(disbandCommand(u.GetId())))
				}
			}
		}
	}
	if p.demoralize {
		for u := range w.Units() {
			// Morale says when a unit flees, which others see. So of those that the player sees it changes only for
			// partners, which nobody strikes.
			if u.Owner == p.player || !p.isFar[u.Hex] && !slices.Contains(p.partners, u.Owner) {
				continue
			}
			// In a long run armies that are beyond supply lose up to 510, so there none may start so low that it flees
			// sooner than in the other match.
			least, spread := int64(1), int64(499)
			if p.long {
				least, spread = 600, 400
			}
			if err := w.SetMorale(u.ID, kernel.Quantity(least+p.rng.Int64N(spread))); err != nil {
				p.t.Fatal(err)
			}
			p.used["morale of others"] = true
		}
	}
	if p.rout && !p.long { // Two are enough, because a way that does not exist is searched for again and again.
		hidden := slices.DeleteFunc(slices.Collect(w.Units()), func(u world.Unit) bool {
			return u.Owner == p.player || slices.ContainsFunc(u.Hex.Range(fleeing), func(h world.Hex) bool { return !p.isFar[h] })
		})
		for range min(2, len(hidden)) {
			if err := w.SetMorale(pick(p.rng, hidden).ID, 0); err != nil {
				p.t.Fatal(err)
			}
		}
		p.other.State().Military.RoutBroken(w)
		if slices.ContainsFunc(hidden, func(u world.Unit) bool { return !p.other.State().Military.Obeys(u.ID) }) {
			p.used["routs of others"] = true
		}
	}
	if p.starve {
		p.cutSupply()
	}
	if p.weaken {
		for u := range w.Units() {
			// Units far away have any strength. Those of partners, which nobody strikes, have another one in the
			// same quarter.
			left := 1 + p.rng.Int64N(int64(u.FullStrength))
			if !p.isFar[u.Hex] {
				if !slices.Contains(p.partners, u.Owner) {
					continue
				}
				// Not so near the next quarter that starving, at the end of a long run, takes it there.
				left = int64(u.FullStrength) - p.rng.Int64N(int64(u.FullStrength)/5)
			}
			if u.Owner == p.player {
				continue
			}
			if err := w.SetStrength(u.ID, kernel.Quantity(left)); err != nil {
				p.t.Fatal(err)
			}
			p.used["strength of others"] = true
		}
	}
	if p.board { // Last, so that nothing above is different for the units that there are without it.
		p.fillShips()
	}
}

// fillShips puts land units aboard a few ships of others. The player may see such a ship, but never who is on it.
func (p *pair) fillShips() {
	w := p.other.State().World
	var ships []world.Unit
	for u := range w.Units() {
		kind, _ := w.Content().Units.Get(u.Type)
		if u.Owner != p.player && kind.Carries > 0 {
			ships = append(ships, u)
		}
	}
	for range min(3, len(ships)) {
		i := p.aboardRNG.IntN(len(ships))
		ship := ships[i]
		ships = slices.Delete(ships, i, i+1)
		kind, _ := w.Content().Units.Get(ship.Type)
		for range 1 + p.aboardRNG.Int64N(kind.Carries) {
			id, err := w.AddUnit(ship.Owner, "pikemen", ship.Hex)
			if err != nil {
				p.t.Fatal(err)
			}
			if err := w.Board(id, ship.ID); err != nil {
				p.t.Fatal(err)
			}
			p.used["passengers of others"] = true
		}
	}
}

// cutSupply makes units of others short of supply, which only their owners are told. A shortage changes when a unit
// flees or starves, which others see. So in a long run it only lacks gunpowder. In a short one, those far away, which
// nobody sees, may have any shortage, and those of partners, which nobody strikes, are only just short.
func (p *pair) cutSupply() {
	s := p.other.State()
	var planted plantedShortages
	for u := range s.World.Units() {
		kind, _ := s.World.Content().Units.Get(u.Type)
		far := p.isFar[u.Hex]
		if u.Owner == p.player || u.Owner == p.foe && !far || !far && !slices.Contains(p.partners, u.Owner) ||
			kind.Class == "" || kind.Class == content.ClassTransport {
			continue
		}
		x := plantedShortage{unit: u.ID, dry: len(kind.Supplies) > 0}
		switch {
		case p.long:
		case far:
			x.ticks, x.dry = 1+p.supplyRNG.Int64N(61), x.dry && p.supplyRNG.IntN(2) == 0
		default:
			x.ticks, x.dry = 1+p.supplyRNG.Int64N(3), x.dry && p.supplyRNG.IntN(2) == 0
		}
		if x.ticks > 0 || x.dry {
			planted = append(planted, x)
		}
	}
	if len(planted) == 0 {
		return
	}
	// No unit is short yet, because no economy tick has passed.
	if _, err := kernel.DecodeState(encoded(p.t, &planted), shortages{s.Military}); err != nil {
		p.t.Fatal(err)
	}
	p.used["supply of others"] = true
}

// plantedShortages is coded as [military.Military.StateSupply] codes what it reads.
type plantedShortages []plantedShortage

type plantedShortage struct {
	unit  world.UnitID
	ticks int64
	dry   bool
}

func (s *plantedShortages) State(c *kernel.Coder) {
	kernel.CodeList(c, (*[]plantedShortage)(s), func(c *kernel.Coder, x *plantedShortage) {
		kernel.CodeInt(c, &x.unit)
		kernel.CodeInt(c, &x.ticks)
		c.Bool(&x.dry)
	})
}

// orderUnseen plans that a rival gives orders to units that the player cannot see.
func (p *pair) orderUnseen(change string, orders func(id uint64, at world.Hex) []*pb.Command) {
	w := p.other.State().World
	hidden := slices.DeleteFunc(slices.Collect(w.Units()), func(u world.Unit) bool {
		return u.Owner == p.player || !p.isFar[u.Hex] || p.seats[u.Owner] == 0 // Minor nations give no orders.
	})
	if len(hidden) == 0 {
		return
	}
	rival := pick(p.rng, hidden).Owner
	view, _ := p.other.View(p.seats[rival])
	for _, u := range view.GetUnits() {
		h, err := world.HexAt(int(u.GetColumn()), int(u.GetRow()))
		if err != nil {
			p.t.Fatal(err)
		}
		if u.GetOwner() != p.keys[rival] || !p.isFar[h] {
			continue
		}
		for _, command := range orders(u.GetId(), h) {
			p.command(change, p.seats[rival], p.pack(command))
		}
	}
}

// enrich gives money and goods to others.
func (p *pair) enrich() {
	assets := p.other.State().Ledger.Assets()
	owner, asset := p.target, economy.Money // The rival that the player asks for money always gets some.
	for range 1 + p.rng.IntN(6) {
		move := economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(owner), Asset: asset,
			Amount: kernel.Quantity(1 + p.rng.Int64N(1e9)), Reason: economy.Endowment,
		}
		owner, asset = pick(p.rng, p.rivals), pick(p.rng, assets)
		if err := p.other.State().Ledger.Move(move); err != nil {
			p.t.Fatal(err)
		}
	}
	p.used["treasuries and stocks"] = true
}

// crowd gives some others ten times the laborers, more than they can feed once their stores are empty. Nothing
// in a match does that so soon, so the test reaches into the economy.
func (p *pair) crowd() {
	provinces := reflect.ValueOf(p.other.State().Economy).Elem().FieldByName("provinces")
	rival := pick(p.rng, p.rivals)
	for x := range p.other.State().World.Provinces() {
		if x.Owner == rival {
			laborers := provinces.Index(int(x.ID) - 1).FieldByName("laborers").Addr().UnsafePointer()
			*(*kernel.Quantity)(laborers) *= 10
		}
	}
	p.empty(rival)
	p.used["people and hunger of others"] = true
}

// impoverish takes everything from some others.
func (p *pair) impoverish() {
	for range 1 + p.rng.IntN(3) {
		p.empty(pick(p.rng, p.rivals))
	}
	p.used["empty stores of others"] = true
}

func (p *pair) empty(rival world.NationID) {
	ledger, account := p.other.State().Ledger, economy.NationAccount(rival)
	var spent []economy.Transfer
	for asset, amount := range ledger.Balances(account) {
		if rival == p.foe && (asset == "grain" || asset == "gunpowder") {
			continue // See newPair.
		}
		if len(p.suitors) > 0 && rival == p.suitors[0] && asset == economy.Money {
			continue // The player sees that it is behind the best suitor, so that one can pay in both matches.
		}
		spent = append(spent, economy.Transfer{
			From: account, To: economy.Outside, Asset: asset, Amount: amount, Reason: economy.Construction,
		})
	}
	if err := ledger.Move(spent...); err != nil {
		p.t.Fatal(err)
	}
}

// relink cuts some roads and ports of a rival, and gives it more of others. Nothing in a match can tear them
// down, so the test reaches into the economy.
func (p *pair) relink() {
	s := p.other.State()
	provinces := reflect.ValueOf(s.Economy).Elem().FieldByName("provinces")
	rival := pick(p.rng, p.rivals)
	var own []world.ProvinceID
	for x := range s.World.Provinces() {
		if x.Owner == rival {
			own = append(own, x.ID)
		}
	}
	for _, id := range own {
		field := provinces.Index(int(id) - 1).FieldByName("buildings")
		buildings := reflect.NewAt(field.Type(), field.Addr().UnsafePointer()).Elem()
		kept := reflect.MakeSlice(buildings.Type(), 0, buildings.Len())
		for i, b := range s.Economy.Buildings(id) {
			link := b.Key == "road" || b.Key == "port"
			if link && p.rng.IntN(2) == 0 {
				p.used["roads and ports of others"] = true
				continue
			}
			kept = reflect.Append(kept, buildings.Index(i))
			if link && len(s.Economy.Buildings(id)) < 6 { // One more of it, which carries more.
				kept = reflect.Append(kept, buildings.Index(i))
				p.used["roads and ports of others"] = true
			}
		}
		buildings.Set(kept)
	}
}

// relocate gives rivals another capital, and lets each order a move to one more province. None of them may trade with the
// player, and no such town may be where the player can besiege it, because the time that cargo and sieges take tells where
// a capital is: see "What a move of the capital shows" in docs/design/anti-cheat.md.
func (p *pair) relocate() {
	const change = "capitals of others"
	w := p.other.State().World
	for _, rival := range p.rivals {
		if rival == p.foe || rival == p.target || slices.Contains(p.traders[:], rival) || slices.Contains(p.partners, rival) {
			continue
		}
		n, _ := w.Nation(rival)
		var others []world.Province
		for x := range w.Provinces() {
			if town, _ := w.Town(x.Town); x.Owner == rival && x.ID != n.Capital && p.isFar[town.Hex] {
				others = append(others, x)
			}
		}
		if len(others) < 2 || !p.isFar[p.town(rival)] {
			continue
		}
		if err := w.SetCapital(rival, others[0].ID); err != nil {
			p.t.Fatal(err)
		}
		p.commandAt(kernel.Tick(p.capitalRNG.IntN(100)), change, p.seats[rival], p.pack(moveCapitalCommand(others[1].Key)))
	}
}

// blockade closes ports of others by hand, until the first round, in which the fleets decide. See secretFleets for those.
func (p *pair) blockade() {
	s := p.other.State()
	rival := pick(p.rng, p.rivals)
	for x := range s.World.Provinces() {
		if x.Owner == rival && p.rng.IntN(2) == 0 && s.Economy.SetBlockade(s.World, x.ID, true) {
			p.used["blockades of others"] = true
		}
	}
}

// deposits returns those of the second match. A match never changes them, so the tests reach into the world.
func (p *pair) deposits() []world.Deposit {
	field := reflect.ValueOf(p.other.State().World).Elem().FieldByName("deposits").FieldByName("rows")
	return unsafe.Slice((*world.Deposit)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
}

// chooseSurveys chooses the provinces that the player surveys, first one with a hidden deposit.
func (p *pair) chooseSurveys() {
	w := p.plain.State().World
	hidden := map[world.ProvinceID]bool{} // For lookup only.
	for d := range w.Deposits() {
		hidden[w.Tile(d.Hex).Province] = hidden[w.Tile(d.Hex).Province] || d.Hidden
	}
	var own, rich []world.ProvinceID
	for x := range w.Provinces() {
		if x.Owner != p.player {
			continue
		}
		own = append(own, x.ID)
		if hidden[x.ID] {
			rich = append(rich, x.ID)
		}
	}
	if len(rich) == 0 {
		rich = own
	}
	p.surveyed = pick(p.rng, rich)
	if own = slices.DeleteFunc(own, func(id world.ProvinceID) bool { return id == p.surveyed }); len(own) > 0 {
		p.abandoned = pick(p.rng, own)
	}
}

// landHex is a hex of land and the province that it is in, which never changes.
type landHex struct {
	hex      world.Hex
	province world.ProvinceID
}

// landOf returns the land of the map from north to south. Looking at every hex takes long with the race
// detector, so a pair does it once.
func landOf(t *testing.T, w *world.World) (land []landHex) {
	t.Helper()
	for row := range world.Height {
		for col := range world.Width {
			h, err := world.HexAt(col, row)
			if err != nil {
				t.Fatal(err)
			}
			if x, ok := w.Province(w.Tile(h).Province); ok && !x.Sea {
				land = append(land, landHex{h, x.ID})
			}
		}
	}
	return land
}

// freeHex returns a land hex without a deposit in one of the provinces of the second match that are chosen,
// and whether it found one.
func (p *pair) freeHex(chosen func(world.Province) bool) (world.Hex, bool) {
	w := p.other.State().World
	taken := map[world.Hex]bool{} // For lookup only.
	for _, d := range p.deposits() {
		taken[d.Hex] = true
	}
	if p.land == nil {
		p.land = landOf(p.t, w)
	}
	isChosen := map[world.ProvinceID]bool{} // For lookup only.
	for x := range w.Provinces() {
		isChosen[x.ID] = chosen(x)
	}
	var free []world.Hex
	for _, l := range p.land {
		if isChosen[l.province] && !taken[l.hex] {
			free = append(free, l.hex)
		}
	}
	if len(free) == 0 {
		return world.Hex{}, false
	}
	return pick(p.rng, free), true
}

// changeOwnDeposits changes what lies hidden in the provinces of the player that it does not survey: other
// goods, deposits that are gone, and new ones.
func (p *pair) changeOwnDeposits() {
	w := p.other.State().World
	rows := p.deposits()
	unfound := func(x world.Province) bool { return x.Owner == p.player && x.ID != p.surveyed }
	foreign := func(x world.Province) bool { return x.Owner != p.player }
	at := func(d world.Deposit) world.Province {
		x, _ := w.Province(w.Tile(d.Hex).Province)
		return x
	}
	for i := range rows {
		if !rows[i].Hidden {
			continue
		}
		own := at(rows[i]).Owner == p.player
		from, to, chance := unfound, foreign, 2 // Half of its own change or go.
		if !own {
			from, to, chance = foreign, unfound, 20 // And a few of others come.
		}
		switch {
		case !from(at(rows[i])) || p.rng.IntN(chance) != 0:
		case own && p.rng.IntN(2) == 0:
			if good := pick(p.rng, rows).Good; good != rows[i].Good {
				rows[i].Good = good
				p.used["deposits of the player"] = true
			}
		default:
			if h, ok := p.freeHex(to); ok {
				rows[i].Hex = h
				p.used["deposits of the player"] = true
			}
		}
	}
}

// findOthers lets a rival survey a province in both matches, in which it finds something else.
func (p *pair) findOthers() {
	rival := pick(p.rng, p.rivals)
	key := p.province(rival)
	w := p.other.State().World
	rows := p.deposits()
	var id world.ProvinceID
	for x := range w.Provinces() {
		if x.Key == key {
			id = x.ID
		}
	}
	p.plan = append(p.plan, planned{tick: kernel.Tick(p.rng.IntN(100)), seat: p.seats[rival], payload: p.pack(prospectCommand(key))})
	for i := range rows { // One more hidden deposit there, moved from elsewhere.
		x, _ := w.Province(w.Tile(rows[i].Hex).Province)
		if !rows[i].Hidden || x.Owner == p.player || x.ID == id {
			continue
		}
		if h, ok := p.freeHex(func(x world.Province) bool { return x.ID == id }); ok {
			rows[i].Hex = h
			p.used["findings of others"] = true
		}
		return
	}
}

// changeDeposits gives other goods to deposits that nobody has prospected, outside the provinces of the
// player.
func (p *pair) changeDeposits() {
	w := p.other.State().World
	rows := p.deposits()
	goods := map[string]bool{}
	for _, d := range rows {
		goods[d.Good] = true
	}
	all := slices.Sorted(maps.Keys(goods))
	for i := range rows {
		province, _ := w.Province(w.Tile(rows[i].Hex).Province)
		if rows[i].Hidden && province.Owner != p.player && p.rng.IntN(2) == 0 {
			rows[i].Good, rows[i].Hidden = pick(p.rng, all), p.rng.IntN(2) == 0
			// A minor nation sells what its visible deposits give, and its offers are open. Hidden ones must not matter.
			rows[i].Hidden = rows[i].Hidden || w.IsMinor(province.Owner)
			p.used["deposits"] = true
		}
	}
}

// planPlayer plans what the player sends, and what others do in both matches.
func (p *pair) planPlayer(hiddenUnit uint64) {
	view, _ := p.plain.View(p.seat)
	var own, foreign []uint64
	for _, u := range view.GetUnits() {
		if u.GetOwner() == p.keys[p.player] {
			own = append(own, u.GetId())
		} else {
			foreign = append(foreign, u.GetId())
		}
	}
	rival := p.target
	theirs, _ := p.plain.View(p.seats[rival])
	both := func(seat kernel.Seat, want kernel.Result, payload []byte) {
		p.plan = append(p.plan, planned{tick: kernel.Tick(p.rng.IntN(310)), seat: seat, payload: payload, want: want})
	}
	const refused = kernel.InvalidTarget
	step := func() int { return p.rng.IntN(6) }
	both(p.seat, kernel.Waiting, p.pack(p.building(p.player)))
	both(p.seat, kernel.Waiting, p.pack(trainCommand(p.province(p.player), 2, 0)))
	both(p.seat, refused, p.pack(queueCommand(p.province(rival), "port", "")))
	both(p.seat, refused, p.pack(queueCommand("atlantis", "port", "")))
	both(p.seat, refused, p.pack(cancelCommand(p.province(rival), 1)))
	both(p.seat, refused, p.pack(cancelCommand("atlantis", 1)))
	both(p.seat, kernel.Accepted, p.pack(recruitCommand(p.province(p.player), "archers")))
	bombards := kernel.NotAble
	if p.plain.State().Tech.Knows(p.player, "gunpowder") {
		bombards = kernel.Accepted
	}
	both(p.seat, bombards, p.pack(recruitCommand(p.province(p.player), "bombards")))
	both(p.seat, refused, p.pack(recruitCommand(p.province(rival), "archers")))
	both(p.seat, refused, p.pack(recruitCommand("atlantis", "archers")))
	both(p.seat, refused, p.pack(cancelRecruitCommand(p.province(rival), 1)))
	both(p.seat, refused, p.pack(cancelRecruitCommand("atlantis", 1)))
	both(p.seat, refused, p.pack(acceptFrom(p.keys[rival], 7)))
	// The other side may or may not have the money, which the answer must not tell.
	both(p.seat, kernel.Waiting, p.pack(proposeTo(p.keys[rival], pays(sender, 5, 0), pays(other, 500_000+p.rng.Int64N(5e6), 0))))
	both(p.seat, refused, p.pack(proposeTo("atlantis", pays(sender, 5, 0))))
	both(p.seat, refused, p.pack(&pb.Command{Intention: &pb.Command_ChooseEvent{
		ChooseEvent: &pb.ChooseEvent{Event: "no_event", Choice: "gift"},
	}}))
	both(p.seat, kernel.Malformed, []byte{0x0a})
	both(p.seat, refused, walk(byViewerID, p.rng.Uint64(), step()))
	both(p.seat, refused, p.pack(disbandCommand(p.rng.Uint64())))
	both(p.seat, kernel.Accepted, p.pack(disbandCommand(own[0])))
	for range maxSteps / 2 {
		both(p.seat, kernel.Accepted, walk(byViewerID, pick(p.rng, own[1:]), step()))
	}
	goal := func() world.Hex { return pick(p.rng, p.town(p.player).Range(maxSteps)) }
	for range 3 {
		both(p.seat, kernel.Waiting, p.pack(marchCommand(goal(), pick(p.rng, own[1:]), pick(p.rng, own[1:]))))
	}
	both(p.seat, kernel.Accepted, p.pack(stopCommand(pick(p.rng, own[1:]))))
	both(p.seat, kernel.Waiting, p.pack(chargeCommand(goal(), own[1:]...)))
	both(p.seat, kernel.Waiting, p.pack(patrolCommand([]world.Hex{goal(), goal()}, pick(p.rng, own[1:]))))
	both(p.seat, kernel.Waiting, p.pack(guardCommand(goal(), pick(p.rng, own[1:]))))
	both(p.seat, kernel.Waiting, p.pack(escortCommand(own[1], own[2])))
	// These two name all units, and one that was sunk by then refuses the whole order, in both matches.
	both(p.seat, kernel.Waiting, p.pack(stanceCommand(pb.Stance_STANCE_AGGRESSIVE, own[1:]...)))
	p.plan = append(p.plan, planned{tick: recallTick, seat: p.seat, payload: p.pack(stopCommand(own[1:]...)), want: kernel.Waiting})
	both(p.seat, refused, p.pack(attackCommand(p.rng.Uint64(), own[1])))
	both(p.seat, refused, p.pack(attackCommand(own[2], own[1])))
	both(p.seat, refused, p.pack(escortCommand(p.rng.Uint64(), own[1])))
	both(p.seat, refused, p.pack(marchCommand(goal(), p.rng.Uint64())))
	both(p.seat, refused, p.pack(stopCommand(own[1], p.rng.Uint64())))
	if len(theirs.GetUnits()) > 0 {
		id := pick(p.rng, theirs.GetUnits()).GetId()
		both(p.seat, refused, p.pack(marchCommand(goal(), id)))
		both(p.seat, refused, p.pack(stopCommand(id)))
		both(p.seat, refused, p.pack(attackCommand(id, own[1])))
		both(p.seat, refused, p.pack(escortCommand(id, own[1])))
		both(p.seat, refused, p.pack(stanceCommand(pb.Stance_STANCE_HOLD, id)))
		both(p.seat, refused, walk(byViewerID, pick(p.rng, theirs.GetUnits()).GetId(), step()))
		both(p.seat, refused, p.pack(disbandCommand(pick(p.rng, theirs.GetUnits()).GetId())))
	}
	if len(foreign) > 0 { // Seen at the start, and perhaps out of sight by then.
		both(p.seat, refused, walk(byViewerID, pick(p.rng, foreign), step()))
		both(p.seat, refused, p.pack(marchCommand(goal(), pick(p.rng, foreign))))
		both(p.seat, refused, p.pack(disbandCommand(pick(p.rng, foreign))))
		for range 2 { // The target may go away before or after.
			both(p.seat, kernel.Waiting, p.pack(attackCommand(pick(p.rng, foreign), own[1:]...)))
		}
	}
	if hiddenUnit != 0 { // The ID of a unit that is only in the second match, as its owner knows it.
		both(p.seat, refused, walk(byViewerID, hiddenUnit, step()))
		both(p.seat, refused, p.pack(marchCommand(goal(), own[1], hiddenUnit)))
		both(p.seat, refused, p.pack(attackCommand(hiddenUnit, own[1])))
		both(p.seat, refused, p.pack(escortCommand(hiddenUnit, own[1])))
		both(p.seat, refused, p.pack(disbandCommand(hiddenUnit)))
	}
	for i, u := range p.units {
		if u.owner != p.player && !p.isFar[u.hex] { // Others come, go and pass by.
			for range p.rng.IntN(maxSteps) {
				both(p.seats[u.owner], kernel.Waiting, walk(byServerID, uint64(i), step())) //nolint:gosec // Small.
			}
			if p.apart(u.hex) { // Only an ally shows it to the player, and it stays away.
				continue
			}
			both(p.seats[u.owner], kernel.Waiting, drill(uint64(i), goal(), false))              //nolint:gosec // Small.
			both(p.seats[u.owner], kernel.Waiting, drill(uint64(i), goal(), p.rng.IntN(2) == 0)) //nolint:gosec // Small.
		}
	}
	both(p.seats[rival], kernel.Waiting, p.pack(p.building(rival)))
	p.planSurveys(both)
	p.planTrade(both, view, theirs)
	p.planResearch(both)
	p.planSpies(both)
}

// planTrade lets the player use the market, and try what it may not.
func (p *pair) planTrade(both func(kernel.Seat, kernel.Result, []byte), view, theirs *pb.ViewSnapshot) {
	const refused = kernel.InvalidTarget
	own := view.GetMarket().GetOwnOffers()[0].GetId()
	partner := p.traders[p.rng.IntN(2)]
	// Before the first economy tick, so that the target sells to the player in it.
	p.plan = append(p.plan, planned{
		tick: kernel.Tick(p.rng.IntN(250)), seat: p.seat, payload: p.pack(postCommand(buys, "silk", 1+p.rng.Int64N(6), 2000)), want: kernel.Accepted,
	})
	both(p.seat, kernel.Accepted, p.pack(postCommand(buys, "grain", 2, 100, p.keys[p.target], p.keys[partner])))
	both(p.seat, kernel.NotAble, p.pack(postCommand(sells, "gold", 100_000, 100)))
	both(p.seat, refused, p.pack(postCommand(buys, "grain", 1, 100, p.keys[partner], "atlantis")))
	both(p.seat, kernel.Accepted, p.pack(cancelOfferCommand(own)))
	both(p.seat, kernel.Accepted, p.pack(tariffCommand(p.keys[p.target], uint32(p.rng.IntN(51))))) //nolint:gosec // Small.
	both(p.seat, refused, p.pack(tariffCommand("atlantis", 5)))
	both(p.seat, kernel.Accepted, p.pack(embargoCommand(p.keys[partner], true)))
	both(p.seat, refused, p.pack(embargoCommand("atlantis", true)))
	// Offers that are not its own: one that never was, one as it sees it, and those of others as they see them.
	both(p.seat, refused, p.pack(cancelOfferCommand(p.rng.Uint64()|1)))
	both(p.seat, refused, p.pack(cancelOfferCommand(view.GetMarket().GetOffers()[0].GetId())))
	both(p.seat, refused, p.pack(cancelOfferCommand(theirs.GetMarket().GetOwnOffers()[0].GetId())))
	for _, rival := range p.rivals {
		hidden, _ := p.other.View(p.seats[rival])
		for _, o := range hidden.GetMarket().GetOwnOffers() {
			if len(o.GetPartners()) > 0 {
				both(p.seat, refused, p.pack(cancelOfferCommand(o.GetId())))
				return
			}
		}
	}
}

// cargo counts the nations other than the player for which goods are under way in a match, and says whether
// some are for the player.
func (p *pair) cargo(s *side) (others int, own bool) {
	for _, rival := range p.rivals {
		if len(s.State().Market.Report(s.State().tradeMatch(), rival).Arrivals) > 0 {
			others++
		}
	}
	return others, len(s.State().Market.Report(s.State().tradeMatch(), p.player).Arrivals) > 0
}

// planResearch lets the player research, and trade technologies with a rival that may know them or not, which
// the answer must not tell.
func (p *pair) planResearch(both func(kernel.Seat, kernel.Result, []byte)) {
	open := p.openTechs(p.plain, p.player)
	both(p.seat, kernel.Accepted, p.pack(queueResearchCommand(open[0])))
	both(p.seat, kernel.Accepted, p.pack(queueResearchCommand(pick(p.rng, open[1:]))))
	both(p.seat, kernel.Waiting, p.pack(cancelResearchCommand(pick(p.rng, open))))
	both(p.seat, kernel.Accepted, p.pack(queueResearchCommand(lateTech)))
	both(p.seat, kernel.InvalidTarget, p.pack(cancelResearchCommand("alchemy")))
	both(p.seat, kernel.NotAble, p.pack(proposeTo(p.keys[p.target], teaches(other, lateTech))))
	if p.offered != "" {
		both(p.seat, kernel.Accepted, p.pack(proposeTo(p.keys[p.target], teaches(sender, p.offered))))
	}
	if p.asked != "" {
		both(p.seat, kernel.Accepted, p.pack(proposeTo(p.keys[p.target], teaches(other, p.asked))))
	}
}

// planSurveys lets the player survey and cancel. Surveys end at the first economy tick here, which is tick
// 300, so everything before it is in order.
func (p *pair) planSurveys(both func(kernel.Seat, kernel.Result, []byte)) {
	w := p.plain.State().World
	key := func(id world.ProvinceID) string {
		x, _ := w.Province(id)
		return x.Key
	}
	at := func(tick kernel.Tick, want kernel.Result, command *pb.Command) {
		p.plan = append(p.plan, planned{tick: tick, seat: p.seat, payload: p.pack(command), want: want})
	}
	const refused = kernel.InvalidTarget
	rival := p.target
	both(p.seat, refused, p.pack(prospectCommand(p.province(rival))))
	both(p.seat, refused, p.pack(prospectCommand("atlantis")))
	both(p.seat, refused, p.pack(cancelProspectCommand(p.province(rival))))
	both(p.seat, refused, p.pack(cancelProspectCommand("atlantis")))
	both(p.seat, refused, p.pack(moveCapitalCommand(p.province(rival))))
	both(p.seat, refused, p.pack(moveCapitalCommand("atlantis")))
	first := kernel.Tick(p.rng.IntN(200))
	at(first, kernel.Accepted, prospectCommand(key(p.surveyed)))
	at(first+1+kernel.Tick(p.rng.IntN(150)), refused, prospectCommand(key(p.surveyed)))
	at(305, kernel.Waiting, queueCommand(key(p.surveyed), "mine", pick(p.rng, []string{"iron_ore", "coal", "gold"})))
	if p.abandoned == 0 {
		return
	}
	second := kernel.Tick(p.rng.IntN(150))
	at(second, kernel.Accepted, prospectCommand(key(p.abandoned)))
	at(second+1+kernel.Tick(p.rng.IntN(100)), kernel.Accepted, cancelProspectCommand(key(p.abandoned)))
	at(310, refused, queueCommand(key(p.abandoned), "mine", pick(p.rng, []string{"iron_ore", "coal", "gold"})))
}

// hiddenUnit returns the ID that the owner uses for a unit that is only in the second match, or 0.
func (p *pair) hiddenUnit() uint64 {
	for _, u := range slices.Concat(p.late, p.early) {
		view, _ := p.other.View(p.seats[u.owner])
		for _, seen := range view.GetUnits() {
			if seen.GetOwner() == p.keys[u.owner] && int(seen.GetColumn()) == u.hex.Col() && int(seen.GetRow()) == u.hex.Row() {
				return seen.GetId()
			}
		}
	}
	return 0
}

// change applies some hidden changes, at least one, and plans the commands.
func (p *pair) change() {
	// The last ones have draws of their own, so that the pairs are otherwise what they were without them.
	own := []*rand.Rand{p.supplyRNG, p.loanRNG, p.aboardRNG, p.siegeRNG, p.ordersRNG, p.warRNG, p.pactRNG, p.allyRNG, p.talksRNG, p.minorRNG, p.vassalRNG, p.voteRNG, p.fleetRNG, p.capitalRNG}
	supply := len(hiddenChanges) - len(own)
	order := p.rng.Perm(supply)
	for _, i := range order[:1+p.rng.IntN(len(order))] {
		hiddenChanges[i].apply(p)
	}
	for i, rng := range own {
		if rng.IntN(2) == 0 {
			hiddenChanges[supply+i].apply(p)
		}
	}
	p.placeOther()
	p.uniteOther()
	p.sameWars()
	p.talkSecretly()
	p.submitSecretly()
	if len(p.used)+len(p.plan) == 0 { // None of them was possible in this match.
		p.enrich()
	}
	p.planPlayer(p.hiddenUnit())
	p.planAllies()
	p.planCongress()
	slices.SortStableFunc(p.plan, func(a, b planned) int { return int(a.tick - b.tick) })
}

// leak changes what a player receives in one batch, as a mistake in the server would. It gets its own copy of the batch,
// and must not change the match, because all leaks look at the same one. See TestPlantedLeaksOnlyWatch.
type leak func(p *pair, s *side, batch []delivery) []delivery

// encourage keeps the units of others near the player from fleeing. A unit that routs goes where its own nation
// thinks that it is safe. That may follow from what is hidden from the player, who may see it: anti-cheat.md says so.
// The units of the player still rout, and those of others far away. No round of combat takes this much morale.
func (p *pair) encourage(s *side) {
	const enough = world.FullMorale / 2
	w := s.State().World
	for u := range w.Units() {
		if u.Morale >= enough || p.isFar[u.Hex] || u.Owner == p.player || slices.Contains(p.partners, u.Owner) {
			continue
		}
		if err := w.SetMorale(u.ID, enough); err != nil {
			p.t.Fatal(err)
		}
	}
}

// play runs both matches up to a tick and collects what the player receives, and would receive with each planted leak.
func (p *pair) play(last kernel.Tick, planted map[string]leak) {
	p.t.Helper()
	for _, s := range []*side{p.plain, p.other} {
		books := s.State().books()
		s.tap = &tap{News: books.News}
		books.News = s.tap
		s.vision.Vision().Follow(books)
		var ok bool
		if s.feed, ok = s.Feed(p.seat); !ok {
			p.t.Fatal("the player has no feed")
		}
		s.leaked = map[string][]delivery{}
		p.deliver(s, nil, planted)
		todo := p.plan
		for number := uint64(1); s.Tick() < last; {
			var batch []delivery
			for ; len(todo) > 0 && todo[0].tick <= s.Tick(); todo, number = todo[1:], number+1 {
				if !todo[0].hidden || s == p.other {
					batch = append(batch, p.submit(s, todo[0], number)...)
				}
			}
			if err := s.Step(); err != nil {
				p.t.Fatal(err)
			}
			p.encourage(s)
			p.deliver(s, batch, planted)
		}
	}
}

func (p *pair) submit(s *side, c planned, number uint64) []delivery {
	p.t.Helper()
	id := kernel.CommandID{15: 1}
	binary.BigEndian.PutUint64(id[:], number)
	p.sent[id] = c
	payload := c.payload
	if len(payload) == walkLength && payload[0] == walkMark && payload[1] == byServerID {
		payload = walk(byServerID, uint64(s.units[binary.BigEndian.Uint64(payload[2:])]), int(payload[walkLength-1]))
	}
	if len(payload) == drillLength && payload[0] == drillMark {
		payload = slices.Clone(payload)
		binary.BigEndian.PutUint64(payload[1:], uint64(s.units[binary.BigEndian.Uint64(payload[1:])]))
	}
	receipt, err := s.Submit(c.seat, id, payload)
	if err != nil {
		p.t.Fatal(err)
	}
	if c.seat != p.seat || receipt.Result == kernel.Waiting {
		return nil
	}
	return []delivery{p.result(id, receipt.Result, 0)} // Refused at once.
}

// result is what the gateway makes of an outcome.
func (p *pair) result(id kernel.CommandID, result kernel.Result, tick kernel.Tick) delivery {
	return delivery{"result", tick, p.encode(&pb.ServerMessage{Message: &pb.ServerMessage_CommandResult{CommandResult: &pb.CommandResult{
		ClientCommandId: fmt.Sprintf("%x", id), Code: pb.CommandResultCode(result), Tick: uint32(tick), //nolint:gosec // Small.
	}}})}
}

func (p *pair) encode(message proto.Message) []byte {
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		p.t.Fatal(err)
	}
	return data
}

// deliver collects everything that reaches the player after a tick: results, the next message of the feed,
// and now and then the whole view.
func (p *pair) deliver(s *side, batch []delivery, planted map[string]leak) {
	tick := s.Tick()
	if tick > 0 {
		for _, o := range s.Outcomes() {
			c := p.sent[o.ID]
			if c.want != kernel.Waiting && o.Result != c.want {
				p.t.Errorf("tick %d: result %d for payload %x, want %d", tick, o.Result, c.payload, c.want)
			}
			if o.Result == kernel.Accepted {
				if c.hidden {
					p.used[c.change] = true
					if c.payload[0] == plantMark {
						p.alliance.planted += int(c.payload[1])
					}
				} else if o.Seat == p.seat {
					p.own++
				}
			}
			if o.Seat == p.seat {
				batch = append(batch, p.result(o.ID, o.Result, tick))
			}
		}
	}
	// Idle ticks look the same, so after a while only some of them are looked at.
	if len(batch) > 0 || tick < 20 || tick%5 == 0 && tick < 400 || tick%300 == 0 {
		message := s.feed.Next()
		p.strikes = p.strikes || len(message.GetViewDelta().GetStrikes()) > 0
		p.ends = p.ends || len(message.GetViewDelta().GetLostUnits()) > 0
		batch = append(batch, delivery{"feed", tick, p.encode(message)})
	}
	if tick%100 == 0 && tick < 400 || tick%6000 == 0 {
		view, _ := s.View(p.seat)
		p.reacted = p.reacted || slices.ContainsFunc(view.GetUnits(), func(u *pb.Unit) bool {
			return u.GetRoute() != nil && u.GetOwner() == p.keys[p.player] && u.GetOrder() == nil
		})
		batch = append(batch, delivery{"view", tick, p.encode(view)})
		journal := s.vision.Vision().Journal(p.player)
		p.journaled = max(p.journaled, len(journal))
		batch = append(batch, delivery{"journal", tick, fmt.Appendf(nil, "%+v", journal)})
		if planted == nil { // The leaks have a look of their own, see leaksToAgent.
			s.read = append(s.read, p.readAsAgent(sight{view: view, journal: journal})...)
		}
	}
	for name, change := range planted {
		s.leaked[name] = append(s.leaked[name], change(p, s, copyOf(batch))...)
	}
	s.got = append(s.got, batch...)
}

// copyOf copies a batch and its data.
func copyOf(batch []delivery) []delivery {
	batch = slices.Clone(batch)
	for i := range batch {
		batch[i].data = bytes.Clone(batch[i].data)
	}
	return batch
}

// firstDifference says how two streams differ, or returns nothing if a player cannot tell them apart.
func firstDifference(a, b []delivery) string {
	for i := range min(len(a), len(b)) {
		if a[i].what != b[i].what || a[i].tick != b[i].tick || !bytes.Equal(a[i].data, b[i].data) {
			return fmt.Sprintf("delivery %d: %s of tick %d with %d bytes, and %s of tick %d with %d bytes",
				i, a[i].what, a[i].tick, len(a[i].data), b[i].what, b[i].tick, len(b[i].data))
		}
	}
	if len(a) != len(b) {
		return fmt.Sprintf("%d deliveries, and %d", len(a), len(b))
	}
	return ""
}

// recruited counts the units of the player, or else of others, that were not there at the start.
func (p *pair) recruited(s *side, byPlayer bool) int {
	count, start := 0, world.UnitID(len(p.units)) //nolint:gosec // Few.
	if s == p.other {
		start += world.UnitID(len(p.early) + len(p.late) + p.alliance.scouts) //nolint:gosec // Few.
	}
	for u := range s.State().World.Units() {
		if u.ID > start && (u.Owner == p.player) == byPlayer {
			count++
		}
	}
	return count
}

// runPair returns a pair that has been played, and how the player could tell the matches apart without the planted leaks.
func runPair(t *testing.T, set *content.Set, seed uint64, last kernel.Tick, planted map[string]leak) (*pair, string) {
	t.Helper()
	p := newPair(t, set, seed)
	p.long = last > shortRun
	p.change()
	atBattle := func(u world.Unit) bool { return p.battle != nil && u.Hex == *p.battle }
	before := p.other.lost(atBattle)
	p.play(last, planted)
	if p.other.lost(atBattle) > before {
		p.used["battles of others"] = true
	}
	for x := range p.other.State().Military.Sieges() {
		if x.Province == p.besieged && x.Progress > 0 {
			p.used["sieges and occupations of others"] = true
		}
	}
	p.countFleets()
	if hash(t, p.plain.Match) == hash(t, p.other.Match) {
		t.Error("the matches are the same, so this proves nothing")
	}
	if difference := firstDifference(p.plain.got, p.other.got); difference != "" {
		return p, difference
	}
	return p, firstDifference(p.plain.read, p.other.read)
}

// quickMarches makes units ten times as fast, so that a short run sees them march some way.
func quickMarches(files fstest.MapFS) {
	for name, file := range files {
		if strings.HasPrefix(name, "units/") {
			file.Data = speedLine.ReplaceAll(file.Data, []byte("${0}0"))
		}
	}
}

var speedLine = regexp.MustCompile(`speed: \d+`)

const shortRun = kernel.Tick(kernel.Economy) + 20

// quickSurveys makes a survey end at the first economy tick, which is within a short run.
func quickSurveys(files fstest.MapFS) {
	file := files["balance/economy.yaml"]
	file.Data = regexp.MustCompile(`(key: survey_ticks.*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}1"))
}

// findings counts the hidden deposits in the province that the player surveys, as it sees them.
func (p *pair) findings() (count int) {
	view, _ := p.plain.View(p.seat)
	x, _ := p.plain.State().World.Province(p.surveyed)
	for _, province := range view.GetEconomy().GetProvinces() {
		if province.GetProvince() != x.Key || !province.GetSurvey().GetFinished() {
			continue
		}
		for _, d := range province.GetDeposits() {
			if d.GetUnderground() {
				count++
			}
		}
	}
	return count
}

// previewEvery is how many pairs there are for one in which the player also asks for previews. Each takes about as long
// as a few hundred ticks.
const previewEvery = 20

// previews has the player try rules in both matches that could find out something: who holds the land and the towns
// around, who comes near its units, and what its proposals and calls lead to. It returns how the answers differ. ok is false
// if the changes made a match that could not be saved, for they do some things that no command can. Such a match cannot be
// copied either.
func (p *pair) previews() (difference string, ok bool) {
	p.t.Helper()
	for _, draft := range []*pb.PutRule{
		fallBackKind(landScope(), 90), fallBackKind(seaScope(), 90), bordersKind("pikemen", 100), stanceKind(landScope(), pb.Stance_STANCE_HOLD),
		proposalsKind("", accepts, -200, 1, 2, 3, 4, 5, 6), callsKind("", accepts, -200, false), buyKind("grain", 1, 1000, 1_000_000),
		recruitKind(p.keys[p.target], "pikemen", 1), // No province has the key of a nation.
	} {
		var answers [2][]byte
		for i, s := range []*side{p.plain, p.other} {
			run, seated, err := s.PreviewOrders(p.seat, &pb.PreviewOrders{Draft: onRule(draft)})
			if err != nil || !seated {
				p.t.Fatal(err, seated)
			}
			said, err := run()
			if errors.Is(err, kernel.ErrEncoding) {
				return "", false
			}
			if err != nil {
				p.t.Fatal(err)
			}
			answers[i] = p.encode(said)
		}
		if !bytes.Equal(answers[0], answers[1]) {
			return fmt.Sprintf("the preview of %v", draft), true
		}
	}
	return "", true
}

// tryEvery is the share of the pairs in which the agent of the player tries orders.
const tryEvery = 10

// tries has the agent of the player try orders in both matches, and returns how it could tell them apart. ok is false if one of
// the matches cannot be copied, as for previews.
func (p *pair) tries() (difference string, ok bool) {
	p.t.Helper()
	agent, show := agents().player(fmt.Sprintf("tries-%p", p))
	defer show(sight{}) // Or the server of all tests would keep both matches until the last pair is done.
	var answers [2][]delivery
	var ceding [2][]bool
	for i, s := range []*side{p.plain, p.other} {
		view, _ := s.View(p.seat)
		broken := false
		show(sight{view: view, try: func(payload []byte) (kernel.Result, error) {
			result, err := s.tryNow(p.seat, payload)
			if broken = broken || errors.Is(err, kernel.ErrEncoding); err != nil && !broken {
				p.t.Error(err)
			}
			// What the gateway would do with the order besides: hold it for the player, or refuse it without the match.
			gives, unsure := s.Cedes(p.seat, payload)
			ceding[i] = append(ceding[i], gives, unsure)
			if gives && result == kernel.Accepted {
				return 0, &mcpserver.Held{State: "waiting"}
			}
			return result, err
		}})
		if answers[i] = read(p.t, agent, view, tried(view)); broken {
			return "", false
		}
	}
	if !slices.Equal(ceding[0], ceding[1]) {
		return "which orders have to wait for the player", true
	}
	return firstDifference(answers[0], answers[1]), true
}

// This is the check of task P3-05. Run one pair again with -run 'TestNonInterference/pairs/17$'.
func TestNonInterference(t *testing.T) {
	t.Parallel()
	set := eventContent(t, "embargo", quickMarches, quickSurveys, quickSpies, quickFleets, withMinors)
	var mu sync.Mutex
	uses := map[string]int{}
	ran, acted := 0, 0
	armies, hiddenArmies := 0, 0 // Pairs in which units were trained, of the player and of others.
	journals := 0                // Pairs in which the journal of the player told something.
	reacted := 0                 // Pairs in which a unit of the player went after another by itself.
	strikes, ends := 0, 0        // Pairs in which the player was told of its strikes, and of how a unit of its own went.
	struck, hit := 0, 0          // Pairs in which units of the player harmed others, and in which they were harmed.
	traded, hiddenTrades := 0, 0 // Pairs with cargo for the player, and with cargo for others in the second match only.
	spied := map[string]int{}    // Pairs in which a mission of the player succeeded, by mission.
	found := 0                   // Pairs in which the survey of the player found something.
	previews := 0                // Pairs in which the player asked for previews.
	tries := 0                   // Pairs in which the agent of the player tried orders.
	signed := 0                  // Pairs in which a rule of another nation signed a treaty.
	former, running := 0, 0      // Pairs with hidden changes after the end of an alliance, and during one.
	t.Run("pairs", func(t *testing.T) {
		for n := range pairCount {
			t.Run(fmt.Sprint(n), func(t *testing.T) {
				t.Parallel()
				last := shortRun
				if n < longPairs {
					last = kernel.Tick(kernel.Governance) + 310
				}
				p, difference := runPair(t, set, uint64(n), last, nil) //nolint:gosec // Not negative.
				asked := false
				if difference == "" && n%previewEvery == 0 {
					difference, asked = p.previews()
				}
				triedOrders := false
				if difference == "" && n%tryEvery == 1 {
					difference, triedOrders = p.tries()
				}
				if difference != "" {
					t.Errorf("%s can tell what is hidden: %s. Changes: %v", p.keys[p.player], difference, slices.Sorted(maps.Keys(p.used)))
				}
				mu.Lock()
				defer mu.Unlock()
				for name := range p.used {
					uses[name]++
				}
				ran++
				if asked {
					previews++
				}
				if triedOrders {
					tries++
				}
				if p.own > 0 {
					acted++
				}
				if p.recruited(p.plain, true) > 0 && p.recruited(p.other, true) > 0 {
					armies++
				}
				if p.recruited(p.other, false) > p.alliance.planted {
					hiddenArmies++
				}
				if p.journaled > 0 {
					journals++
				}
				if p.reacted {
					reacted++
				}
				if p.strikes {
					strikes++
				}
				if p.ends {
					ends++
				}
				if p.plain.lost(func(u world.Unit) bool { return u.Owner != p.player }) > 0 {
					struck++
				}
				if p.plain.lost(func(u world.Unit) bool { return u.Owner == p.player }) > 0 {
					hit++
				}
				for _, mission := range p.successes() {
					spied[mission]++
				}
				if p.findings() > 0 {
					found++
				}
				if p.ruleSigned() {
					signed++
				}
				if p.used[alliesChange] && p.alliance.ends {
					former++
				} else if p.used[alliesChange] {
					running++
				}
				open, own := p.cargo(p.plain)
				if own {
					traded++
				}
				if all, _ := p.cargo(p.other); all > open {
					hiddenTrades++
				}
			})
		}
	})
	if ran < pairCount {
		return // Only some were asked for.
	}
	for _, change := range hiddenChanges {
		t.Logf("%-24s %d pairs", change.name, uses[change.name])
		if uses[change.name] < minUses {
			t.Errorf("only %d pairs had other %s, want %d", uses[change.name], change.name, minUses)
		}
	}
	t.Logf("cargo of others was raided in %d pairs, and their ports closed in %d", uses[raidsChange], uses[portsChange])
	if uses[raidsChange] < minUses/2 || uses[portsChange] < minUses/4 {
		t.Errorf("cargo of others was raided in only %d pairs, or their ports closed in only %d", uses[raidsChange], uses[portsChange])
	}
	if acted < pairCount*9/10 {
		t.Errorf("the player did something in only %d pairs", acted)
	}
	if armies < longPairs/2 || hiddenArmies < 2 {
		t.Errorf("new units of the player in %d pairs, and of others in %d", armies, hiddenArmies)
	}
	t.Logf("the journal of the player told something in %d pairs", journals)
	if journals < pairCount/2 {
		t.Errorf("the journal of the player told something in only %d pairs", journals)
	}
	t.Logf("units of the player went after others in %d pairs", reacted)
	if reacted < minUses {
		t.Errorf("units of the player went after others in only %d pairs", reacted)
	}
	t.Logf("units of the player harmed others in %d pairs and were harmed in %d", struck, hit)
	if struck < minUses || hit < minUses {
		t.Errorf("units of the player harmed others in only %d pairs, or were harmed in only %d", struck, hit)
	}
	t.Logf("the player was told of its strikes in %d pairs, and of how a unit went in %d", strikes, ends)
	if strikes < minUses || ends < pairCount/2 {
		t.Errorf("the player was told of its strikes in only %d pairs, or of how a unit went in only %d", strikes, ends)
	}
	t.Logf("the player traded in %d pairs, and others in secret in %d", traded, hiddenTrades)
	if traded < pairCount/2 || hiddenTrades < minUses {
		t.Errorf("the player traded in only %d pairs, or others in secret in only %d", traded, hiddenTrades)
	}
	t.Logf("missions of the player succeeded in %v pairs", spied)
	for _, mission := range []pb.SpyMission{scouts, steals, sabotages} {
		if spied[mission.String()] < minUses {
			t.Errorf("%s of the player succeeded in only %d pairs", mission, spied[mission.String()])
		}
	}
	t.Logf("a rule of another nation signed a treaty in %d pairs", signed)
	if signed < minUses {
		t.Errorf("a rule of another nation signed a treaty in only %d pairs", signed)
	}
	t.Logf("a former ally hid something in %d pairs, and an ally in %d", former, running)
	if former < minUses || running < minUses/2 {
		t.Errorf("a former ally hid something in only %d pairs, or an ally in only %d", former, running)
	}
	t.Logf("the player asked for previews in %d pairs", previews)
	if previews < pairCount/previewEvery/2 {
		t.Errorf("the player asked for previews in only %d pairs", previews)
	}
	t.Logf("the agent of the player tried orders in %d pairs", tries)
	if tries < pairCount/tryEvery/2 {
		t.Errorf("the agent of the player tried orders in only %d pairs", tries)
	}
	t.Logf("the player found something in %d pairs", found)
	if found < pairCount/2 {
		t.Errorf("the player found something in only %d pairs", found)
	}
}

// leaks are mistakes that the test has to find.
var leaks = map[string]leak{
	"unit IDs that count all units": func(p *pair, s *side, batch []delivery) []delivery {
		highest := uint64(0)
		for u := range s.State().World.Units() {
			highest = uint64(u.ID)
		}
		for i := range batch {
			message := &pb.ServerMessage{}
			if batch[i].what != "feed" {
				continue
			}
			if err := proto.Unmarshal(batch[i].data, message); err != nil {
				p.t.Fatal(err)
			}
			if units := message.GetViewSnapshot().GetUnits(); len(units) > 0 {
				units[0].Id = highest
				batch[i].data = p.encode(message)
			}
		}
		return batch
	},
	"the treasury of a rival": func(p *pair, s *side, batch []delivery) []delivery {
		for i := range batch {
			balance := s.State().Ledger.Balance(economy.NationAccount(p.rivals[0]), economy.Money)
			batch[i].data = binary.BigEndian.AppendUint64(batch[i].data, uint64(balance)) //nolint:gosec // Only compared.
		}
		return batch
	},
	// The next two are mistakes in the economy of the player.
	"the flows of all nations": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeEconomy(batch, func(e *pb.Economy) {
			e.Flows = append(e.Flows, &pb.Flow{
				Good: "grain", Reason: pb.FlowReason_FLOW_REASON_EXTRACTION,
				Gained: int64(s.State().Ledger.Flow(economy.Extraction, "grain")),
				Lost:   int64(s.State().Ledger.Flow(economy.Consumption, "grain")),
			})
		})
	},
	"a place for a mine on a hidden deposit": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeEconomy(batch, func(e *pb.Economy) {
			w := s.State().World
			for d := range w.Deposits() {
				if at, _ := w.Province(w.Tile(d.Hex).Province); at.Owner == p.player {
					e.Provinces[0].CanBuild = append(e.Provinces[0].CanBuild, &pb.BuildingChoice{Building: "mine", Goods: []string{d.Good}})
				}
			}
		})
	},
	"the pacts, notices and calls of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			book, o := dutyBook{s.State()}, &pb.Obligations{}
			for _, rival := range p.rivals {
				for _, bond := range book.Bonds(rival) {
					o.Pacts = append(o.Pacts, &pb.Pact{Nation: p.keys[bond.Other], NoticeTicks: uint32(bond.Notice)}) //nolint:gosec // Small.
				}
				for range book.Notices(rival) {
					o.Notices = append(o.Notices, &pb.WarNotice{Nation: p.keys[rival]})
				}
				for range book.Calls(rival) {
					o.Calls = append(o.Calls, &pb.CallToWar{Nation: p.keys[rival]})
				}
			}
			view.Obligations = o
		})
	},
	"the favour that a minor nation has for others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for _, rival := range p.rivals {
				for _, x := range s.State().Courts.Suits(rival) {
					view.MinorNations = append(view.MinorNations, &pb.MinorNation{Favour: uint32(x.Favour)}) //nolint:gosec // Small.
				}
			}
		})
	},
	// The next two are in the feed only, like what they are mistakes in.
	"strikes of the units of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeDelta(batch, func(delta *pb.ViewDelta) {
			for _, x := range s.tap.strikes {
				if u, alive := s.State().World.Unit(x.Unit); alive && u.Owner != p.player {
					delta.Strikes = append(delta.Strikes, &pb.Strike{})
				}
			}
		})
	},
	"how the units of others went": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeDelta(batch, func(delta *pb.ViewDelta) {
			delta.LostUnits = nil
			for _, x := range s.tap.ended {
				delta.LostUnits = append(delta.LostUnits, &pb.LostUnit{Reason: pb.UnitEnd(x.Why)})
			}
		})
	},
	"the historical events of others": func(p *pair, s *side, batch []delivery) []delivery {
		// In the feed, because no view comes between the answer and the end of a short run.
		view, book := &pb.HistoricalEvents{}, eventBook{s.State()}
		for _, rival := range p.rivals {
			for _, x := range book.Questions(rival) {
				view.Questions = append(view.Questions, &pb.EventQuestion{Event: x.Event.Key})
			}
			for _, x := range book.Happened(rival) {
				view.Happened = append(view.Happened, &pb.HistoricalEvent{Event: x.Event.Key, Choice: x.Answer})
			}
		}
		for i := range batch {
			if batch[i].what == "feed" {
				batch[i].data = append(batch[i].data, p.encode(view)...)
			}
		}
		return batch
	},
	"the tributes of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			view.Vassalages = &pb.Vassalages{}
			for _, rival := range p.rivals {
				for _, x := range s.State().Treaties.Of(rival) {
					for _, c := range x.Clauses {
						if term, ok := c.Term.(*diplomacy.Vassalage); ok {
							view.Vassalages.Vassals = append(view.Vassalages.Vassals, &pb.Vassal{SinceTick: uint32(term.Tribute)}) //nolint:gosec // Small.
						}
					}
				}
			}
		})
	},
	"the points and conferences of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			book, talks := peaceBook{s.State()}, &pb.PeaceTalks{}
			for _, rival := range p.rivals {
				for _, x := range book.Scores(rival) {
					talks.Points = append(talks.Points, &pb.WarPoints{Nation: p.keys[rival], Own: uint32(x.Own)}) //nolint:gosec // Small.
				}
				for _, x := range book.Sheets(rival) {
					talks.Conferences = append(talks.Conferences, &pb.PeaceConference{Nation: p.keys[x.Enemy]})
				}
			}
			view.PeaceTalks = talks
		})
	},
	votesChange: func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for _, rival := range p.rivals {
				if favour, cast := s.State().Congress.Ballot(rival); cast {
					view.Congress.Last = &pb.ResolutionResult{Votes: []*pb.DelegateVote{{Nation: p.keys[rival], Favour: favour}}}
				}
			}
		})
	},
	"a message when others act": func(p *pair, s *side, batch []delivery) []delivery {
		if s.Tick() > 0 && slices.ContainsFunc(s.Outcomes(), func(o kernel.Outcome) bool { return o.Seat != p.seat }) {
			batch = append(batch, delivery{what: "notice", tick: s.Tick()})
		}
		return batch
	},
	"another answer for a unit out of sight": func(p *pair, s *side, batch []delivery) []delivery {
		return p.otherAnswer(s, batch, func(payload []byte) bool {
			return len(payload) == walkLength && payload[0] == walkMark && p.existsForRival(s, payload)
		})
	},
	"a refusal that knows of a hidden deposit": func(p *pair, s *side, batch []delivery) []delivery {
		return p.otherAnswer(s, batch, func(payload []byte) bool {
			command := &pb.Command{}
			if proto.Unmarshal(payload, command) != nil || command.GetProspectProvince() == nil {
				return false
			}
			w := s.State().World
			for d := range w.Deposits() {
				x, _ := w.Province(w.Tile(d.Hex).Province)
				if d.Hidden && x.Key == command.GetProspectProvince().GetProvince() {
					return true
				}
			}
			return false
		})
	},
	"a deposit that nobody has found, in the list": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeEconomy(batch, func(e *pb.Economy) {
			w := s.State().World
			for d := range w.Deposits() {
				x, _ := w.Province(w.Tile(d.Hex).Province)
				for _, province := range e.Provinces {
					if d.Hidden && province.Province == x.Key {
						province.Deposits = append(province.Deposits, &pb.ProvinceDeposit{Good: d.Good})
					}
				}
			}
		})
	},
	"who makes research cheaper": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeTechnology(batch, func(list *pb.Technology) {
			for _, u := range list.Unknown {
				for i, rival := range p.rivals {
					if p.touches(rival) && s.State().Tech.Knows(rival, content.TechRef(u.Technology)) {
						u.Done += 1 << i
					}
				}
			}
		})
	},
	"what a stranger knows": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeTechnology(batch, func(list *pb.Technology) {
			for _, u := range list.Unknown {
				for _, rival := range p.rivals {
					if !p.touches(rival) && s.State().Tech.Knows(rival, content.TechRef(u.Technology)) {
						u.DiscountPercent++
					}
				}
			}
		})
	},
	"a refusal that knows what another nation knows": func(p *pair, s *side, batch []delivery) []delivery {
		return p.otherAnswer(s, batch, func(payload []byte) bool {
			command := &pb.Command{}
			if proto.Unmarshal(payload, command) != nil || command.GetProposeTreaty() == nil {
				return false
			}
			term := command.GetProposeTreaty().GetTerms()[0].GetTechnology()
			return term.GetGiver() == sender && s.State().Tech.Knows(p.target, content.TechRef(term.GetTechnology()))
		})
	},
	"the morale of others": func(p *pair, s *side, batch []delivery) []delivery {
		var sum kernel.Quantity // Of the units that the player sees, which are the same in both matches.
		for u := range s.State().World.Units() {
			if u.Owner != p.player && s.vision.Vision().Level(p.player, u.Hex) == vision.Visible {
				sum += u.Morale
			}
		}
		for i := range batch {
			batch[i].data = binary.BigEndian.AppendUint64(batch[i].data, uint64(sum)) //nolint:gosec // Only compared.
		}
		return batch
	},
	"the exact strength of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeUnitsSeen(s, batch, func(u *pb.Unit, _ world.Order) {
			id, _ := s.vision.Vision().Unit(p.player, u.GetId())
			unit, _ := s.State().World.Unit(id)
			u.Strength = uint32(unit.Strength) //nolint:gosec // Small.
		})
	},
	"the way of units out of sight": func(p *pair, s *side, batch []delivery) []delivery {
		var ways []byte
		for m := range s.State().Military.Marches() {
			u, _ := s.State().World.Unit(m.Unit)
			if u.Owner != p.player && s.vision.Vision().Level(p.player, u.Hex) != vision.Visible {
				ways = append(ways, p.encode(&pb.UnitMove{
					Step:  &pb.UnitStep{Column: uint32(m.Route[0].Col()), Row: uint32(m.Route[0].Row()), FromTick: uint32(m.From), ToTick: uint32(m.To)}, //nolint:gosec // Small.
					Route: &pb.UnitRoute{Hexes: []uint32{uint32(len(m.Route))}},                                                                          //nolint:gosec // Small.
				})...)
			}
		}
		for i := range batch {
			if batch[i].what == "feed" {
				batch[i].data = append(batch[i].data, ways...)
			}
		}
		return batch
	},
	"the stances of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeUnitsSeen(s, batch, func(u *pb.Unit, o world.Order) { u.Stance = pb.Stance(o.Stance) })
	},
	"the orders of others": func(p *pair, s *side, batch []delivery) []delivery {
		var orders []byte // Of all units, as if the server had sent them for those out of sight too.
		for o := range s.State().Military.Orders() {
			if u, _ := s.State().World.Unit(o.Unit); u.Owner != p.player {
				orders = append(orders, byte(o.Kind))
			}
		}
		for i := range batch {
			if batch[i].what == "feed" {
				batch[i].data = append(batch[i].data, orders...)
			}
		}
		return batch
	},
	"an offer for others in the list": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for _, rival := range p.rivals {
				for _, o := range s.State().Market.Report(s.State().tradeMatch(), rival).Offers {
					if o.Nation == rival && len(o.Partners) > 0 {
						view.Market.Offers = append(view.Market.Offers, &pb.Offer{Good: string(o.Good), Quantity: int64(o.Quantity)})
					}
				}
			}
		})
	},
	"the cargo of others": func(p *pair, s *side, batch []delivery) []delivery {
		others, _ := p.cargo(s)
		for i := range batch {
			batch[i].data = append(batch[i].data, byte(others)) //nolint:gosec // At most 15.
		}
		return batch
	},
	"the tariffs and embargoes of others": func(p *pair, s *side, batch []delivery) []delivery {
		var sum int64
		for _, rival := range p.rivals {
			for _, partner := range s.State().Market.Report(s.State().tradeMatch(), rival).Partners {
				if partner.Nation != p.player {
					sum += partner.Tariff
				}
				if partner.Nation != p.player && partner.Embargo {
					sum += 1000
				}
			}
		}
		for i := range batch {
			batch[i].data = binary.BigEndian.AppendUint64(batch[i].data, uint64(sum)) //nolint:gosec // Only compared.
		}
		return batch
	},
	"another answer for an offer of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.otherAnswer(s, batch, func(payload []byte) bool {
			command := &pb.Command{}
			if proto.Unmarshal(payload, command) != nil || command.GetCancelOffer() == nil {
				return false
			}
			return slices.ContainsFunc(p.rivals, func(rival world.NationID) bool {
				serial, ok := s.vision.Vision().Offer(rival, command.GetCancelOffer().GetOffer())
				return ok && s.State().Market.Owns(rival, serial)
			})
		})
	},
	"the relation between two others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			relation, _ := s.State().Relations.Relation(p.rivals[0], p.rivals[1])
			for _, r := range view.GetRelations() {
				if r.GetNation() == p.keys[p.rivals[0]] {
					r.Relation += int32(relation) //nolint:gosec // A few hundred points.
				}
			}
		})
	},
	"how many treaties others have": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for a := range s.State().Treaties.InForce() {
				if a == p.rivals[0] && view.GetTreaties() != nil {
					view.Treaties.Treaties[0].Number++
				}
			}
		})
	},
	"counter-spies in the chance of capture": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for _, rival := range p.rivals {
				for _, guard := range s.State().Espionage.Report(rival).Spies {
					if guard.Duty == espionage.Counter {
						view.Espionage.Spies[0].Chances[0].LeastCapturePercent += 10
					}
				}
			}
		})
	},
	"a mission of another player that nobody noticed": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for _, rival := range p.rivals {
				for _, spy := range s.State().Espionage.Report(rival).Spies {
					if spy.Target == p.player {
						view.Espionage.Reports = append(view.Espionage.Reports, &pb.SpyReport{Nation: p.keys[rival]})
					}
				}
			}
		})
	},
	"how many buildings of others rest": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeEconomy(batch, func(e *pb.Economy) {
			for x := range s.State().World.Provinces() {
				if x.Owner != p.player && len(s.State().Economy.Buildings(x.ID)) > s.State().Economy.Working(x.ID) {
					e.Provinces[0].FreeSlots++
				}
			}
		})
	},
	"how much others recruit": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeEconomy(batch, func(e *pb.Economy) {
			for x := range s.State().World.Provinces() {
				if x.Owner != p.player {
					e.UnitTerms[0].People += int64(len(s.State().Military.Queue(x.ID)))
				}
			}
		})
	},
	"a refusal to steal what is not there": func(p *pair, s *side, batch []delivery) []delivery {
		return p.otherAnswer(s, batch, func(payload []byte) bool {
			command := &pb.Command{}
			if proto.Unmarshal(payload, command) != nil || command.GetSendSpy().GetTechnology() == "" {
				return false
			}
			return !s.State().Tech.Knows(p.target, content.TechRef(command.GetSendSpy().GetTechnology()))
		})
	},
	"how many lines the journals of others have": func(p *pair, s *side, batch []delivery) []delivery {
		for i := range batch {
			for _, rival := range p.rivals {
				if batch[i].what == "journal" {
					batch[i].data = fmt.Append(batch[i].data, len(s.vision.Vision().Journal(rival)))
				}
			}
		}
		return batch
	},
	"the bands of this moment": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			board := newestBoard(p.t, s.State())
			sample, _ := board.Shown(6 * hour)
			view.Scoreboard = &pb.Scoreboard{Tick: view.GetTick()}
			for _, b := range sample.Nations {
				view.Scoreboard.Nations = append(view.Scoreboard.Nations, &pb.NationBands{
					Nation: p.keys[b.Nation], Economy: pb.ScoreBand(b.Economy), Diplomacy: pb.ScoreBand(b.Diplomacy), Military: pb.ScoreBand(b.Military),
				})
			}
		})
	},
	"the exact scores of others": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			view.Scoreboard = &pb.Scoreboard{}
			for _, x := range p.exactScores(s) {
				if x.Nation != p.player {
					view.Scoreboard.Tick = view.Scoreboard.Tick*31 + uint32(x.Total()) //nolint:gosec // At most 3,000.
				}
			}
		})
	},
	"the exact score of the player": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			for _, x := range p.exactScores(s) {
				if x.Nation == p.player {
					view.Scoreboard = &pb.Scoreboard{Tick: uint32(x.Total())} //nolint:gosec // At most 3,000.
				}
			}
		})
	},
	"the totals that are kept for the results": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			var archive victory.Archive
			archive.Note(victory.Day, p.exactScores(s))
			view.Scoreboard = &pb.Scoreboard{}
			for _, x := range archive.Days()[0].Nations {
				view.Scoreboard.Tick = view.Scoreboard.Tick*31 + uint32(x.Points) //nolint:gosec // At most 3,000.
			}
		})
	},
	"the score that only the player itself gets early": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			sample, _ := newestBoard(p.t, s.State()).Shown(6 * hour)
			for _, b := range sample.Nations {
				if b.Nation == p.player {
					view.Scoreboard = &pb.Scoreboard{Nations: []*pb.NationBands{{Economy: pb.ScoreBand(b.Economy), Military: pb.ScoreBand(b.Military)}}}
				}
			}
		})
	},
	"the places of a season that waits to be shown": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			season := &pb.Season{Number: 1}
			for i, nation := range p.seasonNow(s) {
				season.Places = append(season.Places, &pb.SeasonPlace{Place: uint32(i + 1), Nation: p.keys[nation]}) //nolint:gosec // At most 16.
			}
			view.Scoreboard = &pb.Scoreboard{Seasons: []*pb.Season{season}}
		})
	},
	"the exact totals in the places of a season": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			season := &pb.Season{Number: 1}
			for _, x := range p.exactScores(s) {
				season.Places = append(season.Places, &pb.SeasonPlace{Place: uint32(x.Total())}) //nolint:gosec // At most 3,000.
			}
			view.Scoreboard = &pb.Scoreboard{Seasons: []*pb.Season{season}}
		})
	},
	"who leads": func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			view.Scoreboard = &pb.Scoreboard{Nations: []*pb.NationBands{{Nation: p.keys[p.exactScores(s)[0].Nation]}}}
		})
	},
	"the place of a command in the queue": func(_ *pair, s *side, batch []delivery) []delivery {
		for i := range batch {
			if batch[i].what == "result" {
				batch[i].data = binary.BigEndian.AppendUint64(batch[i].data, uint64(s.Last())) //nolint:gosec // Only compared.
			}
		}
		return batch
	},
}

// otherAnswer answers those commands of the player differently that wrong picks.
func (p *pair) otherAnswer(s *side, batch []delivery, wrong func(payload []byte) bool) []delivery {
	if s.Tick() == 0 {
		return batch
	}
	results := 0
	for _, o := range s.Outcomes() {
		if o.Seat != p.seat {
			continue
		}
		payload := p.sent[o.ID].payload
		for i := results; i < len(batch); i++ {
			if batch[i].what == "result" && batch[i].tick == s.Tick() {
				if wrong(payload) {
					batch[i] = p.result(o.ID, kernel.NotAble, s.Tick())
				}
				results = i + 1
				break
			}
		}
	}
	return batch
}

// changeUnitsSeen changes the foreign units in every whole view of a batch, given their orders.
func (p *pair) changeUnitsSeen(s *side, batch []delivery, change func(*pb.Unit, world.Order)) []delivery {
	orders := map[world.UnitID]world.Order{} // For lookup only.
	for o := range s.State().Military.Orders() {
		orders[o.Unit] = o
	}
	for i := range batch {
		if batch[i].what != "view" {
			continue
		}
		view := &pb.ViewSnapshot{}
		if err := proto.Unmarshal(batch[i].data, view); err != nil {
			p.t.Fatal(err)
		}
		for _, u := range view.GetUnits() {
			if id, ok := s.vision.Vision().Unit(p.player, u.GetId()); ok && u.GetOwner() != p.keys[p.player] {
				change(u, orders[id])
			}
		}
		batch[i].data = p.encode(view)
	}
	return batch
}

// changeEconomy changes the economy in every whole view of a batch.
func (p *pair) changeEconomy(batch []delivery, change func(*pb.Economy)) []delivery {
	return p.changeView(batch, func(view *pb.ViewSnapshot) { change(view.GetEconomy()) })
}

// exactScores returns the scores of a match now, the best first.
func (p *pair) exactScores(s *side) []victory.Score {
	list, err := s.State().Scores()
	if err != nil {
		p.t.Fatal(err)
	}
	return list
}

// seasonNow returns the order that a season has which ends now.
func (p *pair) seasonNow(s *side) []world.NationID {
	const season = 30 * victory.Day
	board := victory.NewBoard(s.State().Board.Rules())
	board.EndSeason(season, p.exactScores(s))
	return board.Seasons(season + 6*hour)[0].Order
}

// newestBoard returns a board with only the bands of now, as if they were of tick 0.
func newestBoard(t *testing.T, s *State) *victory.Board {
	board := victory.NewBoard(s.Board.Rules())
	scores, err := s.Scores()
	if err != nil {
		t.Fatal(err)
	}
	board.Record(0, scores)
	return board
}

// changeView changes every whole view of a batch.
func (p *pair) changeView(batch []delivery, change func(*pb.ViewSnapshot)) []delivery {
	for i := range batch {
		if batch[i].what != "view" {
			continue
		}
		view := &pb.ViewSnapshot{}
		if err := proto.Unmarshal(batch[i].data, view); err != nil {
			p.t.Fatal(err)
		}
		change(view)
		batch[i].data = p.encode(view)
	}
	return batch
}

// changeDelta changes every delta of a batch.
func (p *pair) changeDelta(batch []delivery, change func(*pb.ViewDelta)) []delivery {
	for i := range batch {
		if batch[i].what != "feed" {
			continue
		}
		message := &pb.ServerMessage{}
		if err := proto.Unmarshal(batch[i].data, message); err != nil {
			p.t.Fatal(err)
		}
		if delta := message.GetViewDelta(); delta != nil {
			change(delta)
			batch[i].data = p.encode(message)
		}
	}
	return batch
}

// changeTechnology is changeEconomy for technology.
func (p *pair) changeTechnology(batch []delivery, change func(*pb.Technology)) []delivery {
	for i := range batch {
		if batch[i].what != "view" {
			continue
		}
		view := &pb.ViewSnapshot{}
		if err := proto.Unmarshal(batch[i].data, view); err != nil {
			p.t.Fatal(err)
		}
		change(view.GetTechnology())
		batch[i].data = p.encode(view)
	}
	return batch
}

// existsForRival reports whether the ID in a walk belongs to a unit of another player.
func (p *pair) existsForRival(s *side, payload []byte) bool {
	return slices.ContainsFunc(p.rivals, func(rival world.NationID) bool {
		_, ok := s.unit(rival, payload)
		return ok
	})
}

// All leaks are planted in the same pairs, because playing a pair takes far longer than looking at it once more. So
// another leak adds little time. Run a single one with -run 'TestPlantedLeaksAreFound/^(pairs|who_leads)$'.
func TestPlantedLeaksAreFound(t *testing.T) {
	t.Parallel()
	const pairs = 20
	set := eventContent(t, "embargo", quickMarches, quickSurveys, quickSpies, quickFleets, withMinors)
	var mu sync.Mutex
	ran, found := 0, map[string]int{}
	inViews, byAgent := map[string]int{}, map[string]int{}
	t.Run("pairs", func(t *testing.T) {
		for seed := range uint64(pairs) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				p, difference := runPair(t, set, seed, shortRun, leaks)
				if difference != "" {
					t.Errorf("the player can tell the matches apart without a leak: %s", difference)
				}
				mu.Lock()
				defer mu.Unlock()
				ran++
				for name := range leaks {
					if firstDifference(p.plain.leaked[name], p.other.leaked[name]) != "" {
						found[name]++
					}
					if byAgent[name] > 0 {
						continue // Once is enough, and asking takes time.
					}
					if inView, toAgent := p.leaksToAgent(name); toAgent {
						byAgent[name], inViews[name] = 1, 1
					} else if inView {
						inViews[name] = 1
					}
				}
			})
		}
	})
	if ran < pairs {
		return // Only some were asked for, or one failed.
	}
	t.Logf("agents noticed %d of the %d leaks that are in the views, of %d leaks", len(byAgent), len(inViews), len(leaks))
	if len(byAgent) < minAgentLeaks {
		t.Errorf("agents noticed only %d leaks", len(byAgent))
	}
	for _, name := range slices.Sorted(maps.Keys(leaks)) {
		t.Run(name, func(t *testing.T) {
			t.Logf("found in %d of %d pairs", found[name], pairs)
			if found[name] == 0 {
				t.Error("nobody noticed the leak")
			}
			if inViews[name] > 0 && byAgent[name] == 0 {
				t.Error("the leak is in the views, and no agent noticed it")
			}
		})
	}
}

// A leak that changed the match could make another one look found, or hide it.
func TestPlantedLeaksOnlyWatch(t *testing.T) {
	t.Parallel()
	set := eventContent(t, "embargo", quickMarches, quickSurveys, quickSpies, quickFleets, withMinors)
	without, _ := runPair(t, set, 0, shortRun, nil)
	with, _ := runPair(t, set, 0, shortRun, leaks)
	for _, sides := range [][2]*side{{without.plain, with.plain}, {without.other, with.other}} {
		if hash(t, sides[0].Match) != hash(t, sides[1].Match) {
			t.Error("the leaks changed the match")
		}
		if difference := firstDifference(sides[0].got, sides[1].got); difference != "" {
			t.Errorf("the leaks changed what the player receives without them: %s", difference)
		}
	}
}
