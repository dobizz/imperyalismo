package diplomacy

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var (
	// ErrAtWar reports a war between two nations that are at war already, or a treaty without peace between
	// two that are at war.
	ErrAtWar = errors.New("the two nations are at war")
	// ErrAtPeace reports peace between two nations that are not at war.
	ErrAtPeace = errors.New("the two nations are not at war")
	// ErrTruce reports a declaration of war during a truce.
	ErrTruce = errors.New("the two nations have a truce")
)

// mostNations is the most nations that the masks of Wars and Courts have room for.
const mostNations = 63

// War is a war between two nations. It is mutual, and public.
type War struct {
	// Aggressor declared it on Defender.
	Aggressor, Defender world.NationID
	// Since is the tick from which it counts.
	Since kernel.Tick
	// Caused says that the aggressor had a cause.
	Caused bool
}

// Truce is the time after a war in which neither nation can declare war on the other.
type Truce struct {
	Other world.NationID
	// Until is the first tick at which war can be declared again.
	Until kernel.Tick
}

// KnownOwner gives who owned a province when a nation last saw it, and whether it has.
type KnownOwner func(world.ProvinceID) (world.NationID, bool)

type truce struct {
	low, high world.NationID
	until     kernel.Tick
}

// wrong is what one nation has last done to another that gives that one a cause for war: it broke a treaty,
// did not repay a loan, or had a spy caught.
type wrong struct {
	victim, offender world.NationID
	tick             kernel.Tick
}

// claim is a province that holder took from claimant by occupation.
type claim struct {
	claimant world.NationID
	province world.ProvinceID
	holder   world.NationID
}

// Wars holds who is at war with whom, the truces, and what gives a nation a cause for war. Create it with
// [NewWars]. It is not safe for concurrent use.
type Wars struct {
	truceTicks, memory, transfer kernel.Tick
	unrest                       int
	// homelands holds the provinces of each nation at the start, at the position of its ID. They follow from the content.
	homelands [][]world.ProvinceID
	// foes holds for each nation, at the position ID - 1, a bit for each nation that it is at war with. It
	// follows from wars.
	foes     []uint64
	wars     []War   // By the lower and then the higher of the two IDs.
	truces   []truce // By pair.
	wrongs   []wrong // By victim and offender.
	claims   []claim // By claimant and province.
	points   pointRules
	scores   []score // By nation and enemy. See points.go.
	prizes   []prize // By nation, enemy and province.
	earned   []int64 // The points of each nation in its wars that are over, at the position ID - 1.
	revision uint64
}

// NewWars returns a world without war, with the rules in the balance numbers of its content.
func NewWars(w *world.World) (*Wars, error) {
	set := w.Content()
	r := reader{set: set}
	positive := func(key string, highest int64) int64 {
		known := len(r.problems)
		n := r.number(key)
		if len(r.problems) == known && (n < 1 || n > highest) {
			r.problems = append(r.problems, fmt.Errorf("%w: %s must be from 1 to %d", ErrBalance, key, highest))
		}
		return n
	}
	const mostHours = 100_000 // Far longer than a match.
	x := &Wars{
		truceTicks: hours(positive("truce_hours", mostHours)),
		memory:     hours(positive("war_cause_hours", mostHours)),
		transfer:   hours(positive("occupation_transfer_hours", mostHours)),
		unrest:     int(positive("war_without_cause_unrest", 100)),
		points:     newPointRules(&r),
	}
	provinces := map[string]world.ProvinceID{} // For lookup only.
	for p := range w.Provinces() {
		provinces[p.Key] = p.ID
	}
	var nations world.NationID
	for n := range w.Nations() {
		if n.ID > mostNations {
			r.problems = append(r.problems, fmt.Errorf("%w: more than %d nations", ErrNation, mostNations))
			break
		}
		nations = max(nations, n.ID)
		c, _ := set.Nations.Get(n.Key)
		for int(n.ID) >= len(x.homelands) {
			x.homelands = append(x.homelands, nil)
		}
		for _, ref := range c.Provinces {
			x.homelands[n.ID] = append(x.homelands[n.ID], provinces[string(ref)])
		}
	}
	x.foes, x.earned = make([]uint64, nations), make([]int64, nations)
	return x, errors.Join(r.problems...)
}

// TransferAfter is how long an occupation lasts until the province goes to the occupier.
func (x *Wars) TransferAfter() kernel.Tick { return x.transfer }

// Unrest is what a war without a cause adds to the unrest of each province of the aggressor.
func (x *Wars) Unrest() int { return x.unrest }

// Revision changes whenever a war, a truce or the points of a war do. It is not part of the state.
func (x *Wars) Revision() uint64 { return x.revision }

// Any reports whether there is a war anywhere.
func (x *Wars) Any() bool { return len(x.wars) > 0 }

// AtWar reports whether two nations are at war. It is quick, for movement and combat ask it often.
func (x *Wars) AtWar(a, b world.NationID) bool {
	return a > 0 && int(a) <= len(x.foes) && b <= mostNations && x.foes[a-1]&(1<<b) != 0
}

// All iterates over the wars, by the lower and then the higher ID of the two.
func (x *Wars) All() iter.Seq[War] { return slices.Values(x.wars) }

// Attacked reports whether a nation is at war with another that declared it.
func (x *Wars) Attacked(nation, by world.NationID) bool {
	i, ok := x.war(nation, by)
	return ok && x.wars[i].Defender == nation
}

// Truces returns the truces of a nation at a tick.
func (x *Wars) Truces(nation world.NationID, tick kernel.Tick) []Truce {
	var list []Truce
	for _, t := range x.truces {
		switch {
		case tick >= t.until:
		case t.low == nation:
			list = append(list, Truce{t.high, t.until})
		case t.high == nation:
			list = append(list, Truce{t.low, t.until})
		}
	}
	return list
}

func comparePairs(a, b, c, d world.NationID) int {
	return cmp.Or(cmp.Compare(min(a, b), min(c, d)), cmp.Compare(max(a, b), max(c, d)))
}

func (x *Wars) war(a, b world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.wars, War{Aggressor: a, Defender: b}, func(w, pair War) int {
		return comparePairs(w.Aggressor, w.Defender, pair.Aggressor, pair.Defender)
	})
}

func (x *Wars) truce(a, b world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.truces, truce{low: min(a, b), high: max(a, b)}, func(t, pair truce) int {
		return comparePairs(t.low, t.high, pair.low, pair.high)
	})
}

// MayDeclare reports why a nation cannot declare war on another at a tick, or nil. Both nations must be of
// the match.
func (x *Wars) MayDeclare(tick kernel.Tick, aggressor, defender world.NationID) error {
	switch {
	case aggressor == defender || !x.has(aggressor) || !x.has(defender):
		return ErrNation
	case x.AtWar(aggressor, defender):
		return ErrAtWar
	}
	if i, ok := x.truce(aggressor, defender); ok && tick < x.truces[i].until {
		return ErrTruce
	}
	return nil
}

func (x *Wars) has(n world.NationID) bool { return n > 0 && int(n) <= len(x.foes) }

// Declare starts a war, if [Wars.MayDeclare] allows it.
func (x *Wars) Declare(tick kernel.Tick, aggressor, defender world.NationID, caused bool) error {
	if err := x.MayDeclare(tick, aggressor, defender); err != nil {
		return err
	}
	i, _ := x.war(aggressor, defender)
	x.wars = slices.Insert(x.wars, i, War{aggressor, defender, tick, caused})
	x.set(aggressor, defender, true)
	if j, ok := x.truce(aggressor, defender); ok {
		x.truces = slices.Delete(x.truces, j, j+1)
	}
	x.revision++
	return nil
}

func (x *Wars) set(a, b world.NationID, war bool) {
	if war {
		x.foes[a-1] |= 1 << b
		x.foes[b-1] |= 1 << a
	} else {
		x.foes[a-1] &^= 1 << b
		x.foes[b-1] &^= 1 << a
	}
}

// End makes peace between two nations that are at war, and starts their truce.
func (x *Wars) End(tick kernel.Tick, a, b world.NationID) error {
	i, ok := x.war(a, b)
	if !ok {
		return ErrAtPeace
	}
	x.wars = slices.Delete(x.wars, i, i+1)
	x.set(a, b, false)
	x.forgetPoints(a, b)
	j, ok := x.truce(a, b)
	if !ok {
		x.truces = slices.Insert(x.truces, j, truce{low: min(a, b), high: max(a, b)})
	}
	x.truces[j].until = tick + x.truceTicks
	x.revision++
	return nil
}

// Finish ends all wars and truces of a nation that is gone. No truce follows.
func (x *Wars) Finish(nation world.NationID) {
	x.wars = slices.DeleteFunc(x.wars, func(w War) bool {
		if w.Aggressor != nation && w.Defender != nation {
			return false
		}
		x.set(w.Aggressor, w.Defender, false)
		x.forgetPoints(w.Aggressor, w.Defender)
		return true
	})
	x.truces = slices.DeleteFunc(x.truces, func(t truce) bool { return t.low == nation || t.high == nation })
	x.revision++
}

func compareWrongs(a, b wrong) int {
	return cmp.Or(cmp.Compare(a.victim, b.victim), cmp.Compare(a.offender, b.offender))
}

// Wronged records that one nation broke a treaty with another, did not repay it, or had a spy caught by it.
func (x *Wars) Wronged(tick kernel.Tick, offender, victim world.NationID) {
	w := wrong{victim, offender, tick}
	i, ok := slices.BinarySearchFunc(x.wrongs, w, compareWrongs)
	if ok {
		x.wrongs[i] = w
		return
	}
	x.wrongs = slices.Insert(x.wrongs, i, w)
}

func compareClaims(a, b claim) int {
	return cmp.Or(cmp.Compare(a.claimant, b.claimant), cmp.Compare(a.province, b.province))
}

// Conquered records that holder took a province from claimant by occupation.
func (x *Wars) Conquered(claimant, holder world.NationID, province world.ProvinceID) {
	c := claim{claimant, province, holder}
	i, ok := slices.BinarySearchFunc(x.claims, c, compareClaims)
	if ok {
		x.claims[i] = c
		return
	}
	x.claims = slices.Insert(x.claims, i, c)
}

// Regained ends the claim of a nation on a province that is its own again.
func (x *Wars) Regained(owner world.NationID, province world.ProvinceID) {
	if i, ok := slices.BinarySearchFunc(x.claims, claim{claimant: owner, province: province}, compareClaims); ok {
		x.claims = slices.Delete(x.claims, i, i+1)
	}
}

// Causes returns a bit for each nation against which a nation has a cause for war at a tick. It follows only
// from what the nation knows: the nation wronged it a short while ago, or owns a province that the nation
// owned at the start or lost to it, as far as owner says.
func (x *Wars) Causes(tick kernel.Tick, nation world.NationID, owner KnownOwner) uint64 {
	var mask uint64
	mark := func(n world.NationID) {
		if n != nation && x.has(n) {
			mask |= 1 << n
		}
	}
	for _, w := range x.wrongs {
		if w.victim == nation && tick-w.tick < x.memory {
			mark(w.offender)
		}
	}
	for _, id := range x.homelandsOf(nation) {
		if now, ok := owner(id); ok {
			mark(now)
		}
	}
	for _, c := range x.claims {
		if c.claimant != nation {
			continue
		}
		// A nation that has not seen the province since it lost it may remember it as its own. It knows who
		// took it, until it sees another owner.
		if now, ok := owner(c.province); !ok || now == c.holder || now == nation {
			mark(c.holder)
		}
	}
	return mask
}

// homelandsOf returns the provinces of a nation at the start.
func (x *Wars) homelandsOf(nation world.NationID) []world.ProvinceID {
	if int64(nation) >= int64(len(x.homelands)) {
		return nil
	}
	return x.homelands[nation]
}

// Claim is a province that a nation has a claim to, and the nation that holds it as far as the claimant knows.
type Claim struct {
	Province world.ProvinceID
	Holder   world.NationID
}

// Claims returns what a nation has a claim to, by province: what it owned at the start or lost by occupation, and what
// another nation owns now, as far as owner says. Those are the claims that give it a cause for war in [Wars.Causes].
func (x *Wars) Claims(nation world.NationID, owner KnownOwner) []Claim {
	var list []Claim
	add := func(id world.ProvinceID, holder world.NationID) {
		c := Claim{id, holder}
		i, ok := slices.BinarySearchFunc(list, c, func(a, b Claim) int { return cmp.Compare(a.Province, b.Province) })
		if !ok && holder != nation && x.has(holder) {
			list = slices.Insert(list, i, c)
		}
	}
	for _, id := range x.homelandsOf(nation) {
		if now, ok := owner(id); ok {
			add(id, now)
		}
	}
	for _, c := range x.claims {
		if c.claimant != nation {
			continue
		}
		if now, ok := owner(c.province); !ok || now == c.holder || now == nation {
			add(c.province, c.holder)
		}
	}
	return list
}

// Prune drops the truces that are over and the wrongs that are forgotten.
func (x *Wars) Prune(tick kernel.Tick) {
	n := len(x.truces)
	x.truces = slices.DeleteFunc(x.truces, func(t truce) bool { return tick >= t.until })
	if len(x.truces) != n {
		x.revision++
	}
	x.wrongs = slices.DeleteFunc(x.wrongs, func(w wrong) bool { return tick-w.tick >= x.memory })
}

// State implements [kernel.Stateful]. When reading, use a value from [NewWars] for the same world.
func (x *Wars) State(c *kernel.Coder) {
	kernel.CodeList(c, &x.wars, func(c *kernel.Coder, w *War) {
		kernel.CodeInt(c, &w.Aggressor)
		kernel.CodeInt(c, &w.Defender)
		kernel.CodeInt(c, &w.Since)
		c.Bool(&w.Caused)
	})
	kernel.CodeList(c, &x.truces, func(c *kernel.Coder, t *truce) {
		kernel.CodeInt(c, &t.low)
		kernel.CodeInt(c, &t.high)
		kernel.CodeInt(c, &t.until)
	})
	kernel.CodeList(c, &x.wrongs, func(c *kernel.Coder, w *wrong) {
		kernel.CodeInt(c, &w.victim)
		kernel.CodeInt(c, &w.offender)
		kernel.CodeInt(c, &w.tick)
	})
	kernel.CodeList(c, &x.claims, func(c *kernel.Coder, y *claim) {
		kernel.CodeInt(c, &y.claimant)
		kernel.CodeInt(c, &y.province)
		kernel.CodeInt(c, &y.holder)
	})
	if c.Reading() && c.Err() == nil {
		x.checkRead(c)
	}
}

// checkRead checks what was read, and builds what follows from it.
func (x *Wars) checkRead(c *kernel.Coder) {
	pair := func(a, b world.NationID) bool { return a != b && x.has(a) && x.has(b) }
	clear(x.foes)
	for i, w := range x.wars {
		if !pair(w.Aggressor, w.Defender) || w.Since < 0 ||
			i > 0 && comparePairs(x.wars[i-1].Aggressor, x.wars[i-1].Defender, w.Aggressor, w.Defender) >= 0 {
			c.Fail("the wars are not valid")
			return
		}
		x.set(w.Aggressor, w.Defender, true)
	}
	for i, t := range x.truces {
		if !pair(t.low, t.high) || t.low > t.high || t.until < 0 || x.AtWar(t.low, t.high) ||
			i > 0 && comparePairs(x.truces[i-1].low, x.truces[i-1].high, t.low, t.high) >= 0 {
			c.Fail("the truces are not valid")
			return
		}
	}
	for i, w := range x.wrongs {
		if !pair(w.victim, w.offender) || w.tick < 0 || i > 0 && compareWrongs(x.wrongs[i-1], w) >= 0 {
			c.Fail("the wrongs are not valid")
			return
		}
	}
	for i, y := range x.claims {
		if !pair(y.claimant, y.holder) || y.province == 0 || i > 0 && compareClaims(x.claims[i-1], y) >= 0 {
			c.Fail("the claims are not valid")
			return
		}
	}
}

// Belligerents says who is at war, and is told what treaties mean for that.
type Belligerents interface {
	AtWar(a, b world.NationID) bool
	// End makes peace between two nations that are at war.
	End(tick kernel.Tick, a, b world.NationID) error
	// Wronged records what gives a nation a cause for war.
	Wronged(tick kernel.Tick, offender, victim world.NationID)
}

// noWar is the Belligerents before [Treaties.UseWars]. Nobody is at war.
type noWar struct{}

func (noWar) AtWar(world.NationID, world.NationID) bool             { return false }
func (noWar) End(kernel.Tick, world.NationID, world.NationID) error { return ErrAtPeace }
func (noWar) Wronged(kernel.Tick, world.NationID, world.NationID)   {}

// UseWars sets who is at war. Until then nobody is.
func (t *Treaties) UseWars(wars Belligerents) { t.wars = wars }

// select2 returns the ids of the treaties and proposals between two nations that match.
func (t *Treaties) select2(a, b world.NationID, match func(*Treaty) bool) []uint32 {
	var ids []uint32
	for i := range t.list {
		if x := &t.list[i]; a != b && x.Side(a) != noSide && x.Side(b) != noSide && match(x) {
			ids = append(ids, x.id)
		}
	}
	return ids
}

func (t *Treaties) byID(id uint32) *Treaty {
	i := slices.IndexFunc(t.list, func(x Treaty) bool { return x.id == id })
	return &t.list[i]
}

// DeclareWar ends what two nations have agreed, for the war that nation declares on other. Every treaty in
// force ends as broken by nation, whose reputation suffers once for all of them, and every open proposal
// lapses.
func (t *Treaties) DeclareWar(
	tick kernel.Tick, ledger *economy.Ledger, relations *Relations, nation, other world.NationID,
) error {
	for _, id := range t.select2(nation, other, func(x *Treaty) bool { return !x.Signed }) {
		if err := t.drop(ledger, t.byID(id)); err != nil {
			return err
		}
	}
	signed := t.select2(nation, other, func(x *Treaty) bool { return x.Signed && t.breakable(x) })
	return t.breakAll(tick, ledger, relations, nation, other, signed)
}

// breakAll ends treaties between two nations as broken by one of them, for one penalty.
func (t *Treaties) breakAll(
	tick kernel.Tick, ledger *economy.Ledger, relations *Relations, nation, other world.NationID, ids []uint32,
) error {
	if len(ids) == 0 {
		return nil
	}
	if err := relations.Record(TreatyBroken, nation, other); err != nil {
		return err
	}
	t.wars.Wronged(tick, nation, other)
	for _, id := range ids {
		x := t.byID(id)
		if err := t.end(tick, ledger, x, x.Side(nation)); err != nil {
			return err
		}
	}
	return nil
}

// dropPeace ends the open proposals of peace between two nations, which have it now.
func (t *Treaties) dropPeace(ledger *economy.Ledger, a, b world.NationID) error {
	for _, id := range t.select2(a, b, func(x *Treaty) bool { return !x.Signed && x.makesPeace() }) {
		if err := t.drop(ledger, t.byID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (t *Treaty) makesPeace() bool {
	return slices.ContainsFunc(t.Clauses, func(c Clause) bool { return c.Term.kind() == kindPeace })
}

// Peace ends the war between the two nations of the treaty with its signature. It moves nothing.
type Peace struct{}

// NewPeace returns a term of peace.
func NewPeace() *Peace { return &Peace{} }

func (*Peace) kind() termKind                             { return kindPeace }
func (*Peace) code(*kernel.Coder)                         {}
func (*Peace) valid(*treatyRules) bool                    { return true }
func (*Peace) length() kernel.Tick                        { return 0 }
func (*Peace) binds(Side) bool                            { return false }
func (*Peace) hold(*parties, Side) []economy.Transfer     { return nil }
func (*Peace) giveBack(*parties, Side) []economy.Transfer { return nil }
func (*Peace) fulfil(*parties) []economy.Transfer         { return nil }
