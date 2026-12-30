package vision

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// client is a player's view, kept as a client would: it knows only the messages. It refuses whatever
// does not fit what it has, or tells it something that it has already.
type client struct {
	sequence, tick uint32
	nation         string
	hexes          map[uint32]clientHex
	towns          map[uint32]bool
	units          map[uint64]clientUnit
	// sieges holds each siege as text, by province and besieger.
	sieges map[string]string
	// warfare is what was last said about wars, and occupations are those of the nation, by province.
	warfare     *pb.Warfare
	occupations map[string]*pb.Occupation
	lastSeen    map[uint32][]clientUnit
	economy     *clientEconomy // Nil until there is one.
	market      *clientMarket  // The same.
	technology  *clientTechnology
	espionage   *clientEspionage
	reach       *pb.SupplyReach
	obligations *pb.Obligations
	peace       *pb.PeaceTalks
	minors      []*pb.MinorNation // By nation.
	vassalages  *pb.Vassalages
	congress    *pb.Congress
	scoreboard  *pb.Scoreboard
	events      *pb.HistoricalEvents
	blockades   *pb.Blockades
	relations   []*pb.Relation // By nation.
	treaties    *pb.Treaties
}

type clientEspionage struct {
	fixed   *pb.Espionage // What never changes.
	spies   map[uint32]*pb.Spy
	reports map[uint32]*pb.SpyReport
}

func (c *clientEspionage) apply(delta *pb.EspionageDelta) error {
	for _, id := range delta.GetRemovedSpies() {
		if c.spies[id] == nil {
			return fmt.Errorf("unknown spy %d is gone", id)
		}
		delete(c.spies, id)
	}
	for _, s := range delta.GetSpies() {
		if proto.Equal(c.spies[s.GetId()], s) {
			return fmt.Errorf("spy %d did not change", s.GetId())
		}
		c.spies[s.GetId()] = s
	}
	for _, number := range delta.GetRemovedReports() {
		if c.reports[number] == nil {
			return fmt.Errorf("unknown report %d is gone", number)
		}
		delete(c.reports, number)
	}
	for _, r := range delta.GetReports() {
		if c.reports[r.GetNumber()] != nil {
			return fmt.Errorf("report %d comes twice", r.GetNumber())
		}
		c.reports[r.GetNumber()] = r
	}
	return nil
}

func (c *clientEspionage) same(d *clientEspionage) bool {
	if c == nil || d == nil {
		return c == d
	}
	return proto.Equal(c.fixed, d.fixed) &&
		maps.EqualFunc(c.spies, d.spies, func(a, b *pb.Spy) bool { return proto.Equal(a, b) }) &&
		maps.EqualFunc(c.reports, d.reports, func(a, b *pb.SpyReport) bool { return proto.Equal(a, b) })
}

type clientTechnology struct {
	known   map[string]bool
	queue   []*pb.Research
	unknown map[string]*pb.UnknownTechnology
	needed  uint32
}

func (c *clientTechnology) apply(delta *pb.TechnologyDelta) error {
	for _, key := range delta.GetLearned() {
		if c.known[key] {
			return fmt.Errorf("%s is learned twice", key)
		}
		c.known[key] = true
		delete(c.unknown, key)
	}
	if delta.Queue != nil {
		if slices.EqualFunc(c.queue, delta.GetQueue().GetEntries(), func(a, b *pb.Research) bool { return proto.Equal(a, b) }) {
			return errors.New("the research queue did not change")
		}
		c.queue = delta.GetQueue().GetEntries()
	}
	for _, u := range delta.GetUnknown() {
		if c.known[u.GetTechnology()] || proto.Equal(c.unknown[u.GetTechnology()], u) {
			return fmt.Errorf("%s is known or did not change", u.GetTechnology())
		}
		c.unknown[u.GetTechnology()] = u
	}
	return nil
}

func (c *clientTechnology) same(d *clientTechnology) bool {
	if c == nil || d == nil {
		return c == d
	}
	return c.needed == d.needed && maps.Equal(c.known, d.known) &&
		slices.EqualFunc(c.queue, d.queue, func(a, b *pb.Research) bool { return proto.Equal(a, b) }) &&
		maps.EqualFunc(c.unknown, d.unknown, func(a, b *pb.UnknownTechnology) bool { return proto.Equal(a, b) })
}

type clientEconomy struct {
	finances  *pb.Finances
	stock     map[string]int64
	flows     map[flowKey][2]int64
	provinces map[string]*pb.ProvinceEconomy
	terms     []*pb.UnitTerms
}

type clientMarket struct {
	offers   map[uint64]string // Offers of all kinds, written out.
	cargo    map[string]int64
	partners map[string]string
	prices   map[string][2]int64
	raids    map[uint32]*pb.Raid
}

type flowKey struct {
	good   string
	reason pb.FlowReason
}

type clientHex struct {
	terrain  pb.Terrain
	province string
	visible  bool
	lastSeen uint32
	owner    string
	occupier string
}

type clientUnit struct {
	hex         uint32
	owner, kind string
	// step and route are as in the messages, written out. They are empty for a unit that stands.
	step, route string
	// order is written out like these, and empty for a unit without one. stance is 0 for foreign units.
	order  string
	stance pb.Stance
	// morale is -1 for foreign units.
	strength uint32
	morale   int
	routed   bool
	supply   pb.SupplyStage
	aboard   uint64
	// full is 0 and lacks false for foreign units.
	full  uint32
	lacks bool
}

func moraleOf(m *uint32) int {
	if m == nil {
		return -1
	}
	return int(*m)
}

func orderText(o *pb.UnitOrder) string {
	if o.GetKind() == pb.OrderKind_ORDER_KIND_UNSPECIFIED {
		return ""
	}
	return fmt.Sprint(o.GetKind(), o.GetHexes(), o.GetTarget())
}

func stepText(s *pb.UnitStep) string {
	if s == nil {
		return ""
	}
	return fmt.Sprintf("%d,%d,%d,%d", s.GetColumn(), s.GetRow(), s.GetFromTick(), s.GetToTick())
}

// routeText writes a route as a list of hexes that each end with a semicolon.
func routeText(r *pb.UnitRoute) string {
	var b strings.Builder
	for _, h := range r.GetHexes() {
		fmt.Fprintf(&b, "%d;", h)
	}
	return b.String()
}

func (c *client) apply(message *pb.ServerMessage) error {
	if view := message.GetViewSnapshot(); view != nil {
		*c = client{
			sequence: view.GetSequence(), tick: view.GetTick(), nation: view.GetNation(),
			hexes: map[uint32]clientHex{}, towns: map[uint32]bool{},
			units: map[uint64]clientUnit{}, lastSeen: map[uint32][]clientUnit{}, sieges: map[string]string{},
			warfare: view.GetWarfare(), occupations: map[string]*pb.Occupation{},
			reach: view.GetSupplyReach(), obligations: view.GetObligations(), peace: view.GetPeaceTalks(),
			minors:     slices.Clone(view.GetMinorNations()),
			vassalages: view.GetVassalages(), congress: view.GetCongress(), blockades: view.GetBlockades(),
			scoreboard: view.GetScoreboard(), events: view.GetHistoricalEvents(),
			relations: slices.Clone(view.GetRelations()), treaties: view.GetTreaties(),
		}
		if err := c.applyOccupations(&pb.OccupationDelta{Occupations: view.GetOccupations()}); err != nil {
			return err
		}
		if err := c.applySieges(&pb.SiegeDelta{Sieges: view.GetSieges()}); err != nil {
			return err
		}
		if e := view.GetEconomy(); e != nil {
			c.economy = &clientEconomy{stock: map[string]int64{}, flows: map[flowKey][2]int64{}, provinces: map[string]*pb.ProvinceEconomy{}}
			if err := c.economy.apply(&pb.EconomyDelta{
				Finances: e.GetFinances(), Stock: e.GetStock(), Flows: e.GetFlows(), Provinces: e.GetProvinces(),
				UnitTerms: e.GetUnitTerms(),
			}); err != nil {
				return err
			}
		}
		if m := view.GetMarket(); m != nil {
			c.market = &clientMarket{map[uint64]string{}, map[string]int64{}, map[string]string{}, map[string][2]int64{}, map[uint32]*pb.Raid{}}
			if err := c.market.apply(&pb.MarketDelta{
				Offers: m.GetOffers(), OwnOffers: m.GetOwnOffers(), Cargo: m.GetCargo(), Partners: m.GetPartners(), Prices: m.GetPrices(), Raids: m.GetRaids(),
			}); err != nil {
				return err
			}
		}
		if t := view.GetTechnology(); t != nil {
			c.technology = &clientTechnology{known: map[string]bool{}, unknown: map[string]*pb.UnknownTechnology{}, needed: t.GetNeeded()}
			c.technology.queue = t.GetQueue()
			if err := c.technology.apply(&pb.TechnologyDelta{Learned: t.GetKnown(), Unknown: t.GetUnknown()}); err != nil {
				return err
			}
		}
		if e := view.GetEspionage(); e != nil {
			c.espionage = &clientEspionage{proto.CloneOf(e), map[uint32]*pb.Spy{}, map[uint32]*pb.SpyReport{}}
			c.espionage.fixed.Spies, c.espionage.fixed.Reports = nil, nil
			if err := c.espionage.apply(&pb.EspionageDelta{Spies: e.GetSpies(), Reports: e.GetReports()}); err != nil {
				return err
			}
		}
		return c.add(view.GetHexes(), view.GetTowns(), view.GetUnits(), view.GetLastSeenUnits())
	}
	delta := message.GetViewDelta()
	if delta.GetSequence() != c.sequence+1 {
		return fmt.Errorf("a delta with number %d after %d", delta.GetSequence(), c.sequence)
	}
	c.sequence, c.tick = delta.GetSequence(), delta.GetTick()
	if e := delta.GetEconomy(); e != nil {
		if proto.Size(e) == 0 {
			return errors.New("an empty change of the economy")
		}
		if err := c.economy.apply(e); err != nil {
			return err
		}
	}
	if m := delta.GetMarket(); m != nil {
		if proto.Size(m) == 0 {
			return errors.New("an empty change of the market")
		}
		if err := c.market.apply(m); err != nil {
			return err
		}
	}
	if t := delta.GetTechnology(); t != nil {
		if proto.Size(t) == 0 {
			return errors.New("an empty change of the technology")
		}
		if err := c.technology.apply(t); err != nil {
			return err
		}
	}
	if e := delta.GetEspionage(); e != nil {
		if proto.Size(e) == 0 {
			return errors.New("an empty change of the espionage")
		}
		if err := c.espionage.apply(e); err != nil {
			return err
		}
	}
	if d := delta.GetSieges(); d != nil {
		if proto.Size(d) == 0 {
			return errors.New("an empty change of the sieges")
		}
		if err := c.applySieges(d); err != nil {
			return err
		}
	}
	if w := delta.GetWarfare(); w != nil {
		// An empty message says that nothing is left.
		if proto.Size(w) == 0 {
			w = nil
		}
		if proto.Equal(c.warfare, w) {
			return errors.New("the wars did not change")
		}
		c.warfare = w
	}
	if d := delta.GetOccupations(); d != nil {
		if proto.Size(d) == 0 {
			return errors.New("an empty change of the occupations")
		}
		if err := c.applyOccupations(d); err != nil {
			return err
		}
	}
	if r := delta.GetSupplyReach(); r != nil {
		if proto.Equal(c.reach, r) {
			return errors.New("the reach of supply did not change")
		}
		c.reach = r
	}
	if o := delta.GetObligations(); o != nil {
		// An empty message says that nothing is left.
		if proto.Size(o) == 0 {
			o = nil
		}
		if proto.Equal(c.obligations, o) {
			return errors.New("the obligations did not change")
		}
		c.obligations = o
	}
	if o := delta.GetPeaceTalks(); o != nil {
		// An empty message says that nothing is left.
		if proto.Size(o) == 0 {
			o = nil
		}
		if proto.Equal(c.peace, o) {
			return errors.New("the peace talks did not change")
		}
		c.peace = o
	}
	if o := delta.GetVassalages(); o != nil {
		if proto.Size(o) == 0 { // Nothing is left.
			o = nil
		}
		if proto.Equal(c.vassalages, o) {
			return errors.New("the vassals did not change")
		}
		c.vassalages = o
	}
	if o := delta.GetCongress(); o != nil {
		if proto.Equal(c.congress, o) {
			return errors.New("the Congress did not change")
		}
		c.congress = o
	}
	if o := delta.GetHistoricalEvents(); o != nil {
		if proto.Equal(c.events, o) {
			return errors.New("the historical events did not change")
		}
		c.events = o
	}
	if o := delta.GetScoreboard(); o != nil {
		if proto.Equal(c.scoreboard, o) {
			return errors.New("the scoreboard did not change")
		}
		c.scoreboard = o
	}
	if o := delta.GetBlockades(); o != nil {
		if proto.Size(o) == 0 { // The last one is over.
			o = nil
		}
		if proto.Equal(c.blockades, o) {
			return errors.New("the blockades did not change")
		}
		c.blockades = o
	}
	for _, n := range delta.GetMinorNations() {
		i, known := slices.BinarySearchFunc(c.minors, n, compareMinors)
		switch {
		case !known:
			c.minors = slices.Insert(c.minors, i, n)
		case proto.Equal(c.minors[i], n):
			return fmt.Errorf("%s did not change", n.GetNation())
		default:
			c.minors[i] = n
		}
	}
	for _, r := range delta.GetRelations() {
		i, known := slices.BinarySearchFunc(c.relations, r, compareRelations)
		switch {
		case !known: // The nation has met a minor one.
			c.relations = slices.Insert(c.relations, i, r)
		case proto.Equal(c.relations[i], r):
			return fmt.Errorf("the entry of %s did not change", r.GetNation())
		default:
			c.relations[i] = r
		}
	}
	if t := delta.GetTreaties(); t != nil {
		// An empty message says that nothing is left.
		if proto.Size(t) == 0 {
			t = nil
		}
		if proto.Equal(c.treaties, t) {
			return errors.New("the treaties did not change")
		}
		c.treaties = t
	}
	for _, change := range delta.GetChangedHexes() {
		if err := c.change(change); err != nil {
			return err
		}
	}
	for _, id := range delta.GetRemovedUnits() {
		if _, ok := c.units[id]; !ok {
			return fmt.Errorf("unknown unit %x is removed", id)
		}
		delete(c.units, id)
	}
	for _, move := range delta.GetMovedUnits() {
		u, ok := c.units[move.GetId()]
		to := move.GetRow()*world.Width + move.GetColumn()
		if !ok {
			return fmt.Errorf("unknown unit %x moves", move.GetId())
		}
		before := u
		u.step = stepText(move.GetStep())
		if move.Route != nil {
			u.route = routeText(move.GetRoute())
		} else if first, rest, ok := strings.Cut(u.route, ";"); ok && first == fmt.Sprint(to) {
			u.route = rest
		}
		u.hex = to
		if move.Order != nil {
			u.order = orderText(move.GetOrder())
		}
		if move.GetStance() != 0 {
			u.stance = move.GetStance()
		}
		if move.GetStrength() != 0 {
			u.strength = move.GetStrength()
		}
		if move.Morale != nil {
			u.morale = moraleOf(move.Morale)
		}
		if move.Routed != nil {
			u.routed = move.GetRouted()
		}
		if move.Supply != nil {
			u.supply = move.GetSupply()
		}
		if move.Aboard != nil {
			u.aboard = move.GetAboard()
		}
		if move.GetFullStrength() != 0 {
			u.full = move.GetFullStrength()
		}
		if move.LacksGoods != nil {
			u.lacks = move.GetLacksGoods()
		}
		if u == before {
			return fmt.Errorf("unit %x at %d does not change", move.GetId(), to)
		}
		c.units[move.GetId()] = u
	}
	return c.add(delta.GetNewHexes(), delta.GetNewTowns(), delta.GetUnits(), delta.GetLastSeenUnits())
}

func (e *clientEconomy) apply(delta *pb.EconomyDelta) error {
	if delta.Finances != nil {
		if proto.Equal(e.finances, delta.GetFinances()) {
			return errors.New("the finances did not change")
		}
		e.finances = delta.GetFinances()
	}
	for _, s := range delta.GetStock() {
		if e.stock[s.GetGood()] == s.GetAmount() {
			return fmt.Errorf("the stock of %s did not change", s.GetGood())
		}
		e.stock[s.GetGood()] = s.GetAmount()
		if s.GetAmount() == 0 {
			delete(e.stock, s.GetGood())
		}
	}
	for _, f := range delta.GetFlows() {
		key, amounts := flowKey{f.GetGood(), f.GetReason()}, [2]int64{f.GetGained(), f.GetLost()}
		if e.flows[key] == amounts {
			return fmt.Errorf("the flow %v did not change", key)
		}
		e.flows[key] = amounts
		if amounts == [2]int64{} {
			delete(e.flows, key)
		}
	}
	for _, p := range delta.GetProvinces() {
		if proto.Equal(e.provinces[p.GetProvince()], p) {
			return fmt.Errorf("the economy of %s did not change", p.GetProvince())
		}
		e.provinces[p.GetProvince()] = p
	}
	if terms := delta.GetUnitTerms(); terms != nil {
		if slices.EqualFunc(e.terms, terms, sameMessage) {
			return errors.New("the terms of units did not change")
		}
		e.terms = terms
	}
	for _, key := range delta.GetLostProvinces() {
		if e.provinces[key] == nil {
			return fmt.Errorf("unknown province %s is lost", key)
		}
		delete(e.provinces, key)
	}
	return nil
}

func (m *clientMarket) apply(delta *pb.MarketDelta) error {
	for _, id := range delta.GetRemovedOffers() {
		if m.offers[id] == "" {
			return fmt.Errorf("unknown offer %x is removed", id)
		}
		delete(m.offers, id)
	}
	offer := func(id uint64, text string) error {
		if m.offers[id] == text {
			return fmt.Errorf("offer %x did not change", id)
		}
		m.offers[id] = text
		return nil
	}
	for _, o := range delta.GetOffers() {
		text := fmt.Sprint(o.GetNation(), o.GetSide(), o.GetGood(), o.GetQuantity(), o.GetPrice())
		if err := offer(o.GetId(), text); err != nil {
			return err
		}
	}
	for _, o := range delta.GetOwnOffers() {
		text := fmt.Sprint("own", o.GetSide(), o.GetGood(), o.GetQuantity(), o.GetPrice(), o.GetPartners())
		if err := offer(o.GetId(), text); err != nil {
			return err
		}
	}
	for _, c := range delta.GetCargo() {
		key := fmt.Sprint(c.GetGood(), c.GetPartner(), c.GetArrivalTick())
		if m.cargo[key] == c.GetAmount() {
			return fmt.Errorf("the cargo %s did not change", key)
		}
		if m.cargo[key] = c.GetAmount(); c.GetAmount() == 0 {
			delete(m.cargo, key)
		}
	}
	for _, p := range delta.GetPartners() {
		text := fmt.Sprint(p.GetTariff(), p.GetTariffAbroad(), p.GetEmbargo(), p.GetEmbargoAbroad(), p.GetEmbargoChangeTick())
		if m.partners[p.GetNation()] == text {
			return fmt.Errorf("trade with %s did not change", p.GetNation())
		}
		m.partners[p.GetNation()] = text
	}
	for _, p := range delta.GetPrices() {
		key, price := fmt.Sprint(p.GetGood(), p.GetHourTick()), [2]int64{p.GetPrice(), p.GetQuantity()}
		if m.prices[key] == price {
			return fmt.Errorf("the price %s did not change", key)
		}
		if m.prices[key] = price; p.GetQuantity() == 0 {
			delete(m.prices, key)
		}
	}
	for _, r := range delta.GetRaids() {
		if m.raids[r.GetNumber()] != nil {
			return fmt.Errorf("raid %d is not new", r.GetNumber())
		}
		m.raids[r.GetNumber()] = r
	}
	for _, number := range delta.GetRemovedRaids() {
		if m.raids[number] == nil {
			return fmt.Errorf("unknown raid %d is gone", number)
		}
		delete(m.raids, number)
	}
	return nil
}

func (m *clientMarket) same(n *clientMarket) bool {
	if m == nil || n == nil {
		return m == n
	}
	return maps.Equal(m.offers, n.offers) && maps.Equal(m.cargo, n.cargo) && maps.Equal(m.partners, n.partners) &&
		maps.Equal(m.prices, n.prices) && maps.EqualFunc(m.raids, n.raids, sameMessage)
}

func (e *clientEconomy) same(f *clientEconomy) bool {
	if e == nil || f == nil {
		return e == f
	}
	return proto.Equal(e.finances, f.finances) && maps.Equal(e.stock, f.stock) && maps.Equal(e.flows, f.flows) &&
		maps.EqualFunc(e.provinces, f.provinces, sameMessage) &&
		slices.EqualFunc(e.terms, f.terms, sameMessage)
}

func sameMessage[T proto.Message](a, b T) bool { return proto.Equal(a, b) }

func (c *client) applyOccupations(d *pb.OccupationDelta) error {
	for _, province := range d.GetRemoved() {
		if c.occupations[province] == nil {
			return fmt.Errorf("unknown occupation of %s ends", province)
		}
		delete(c.occupations, province)
	}
	for _, o := range d.GetOccupations() {
		if proto.Equal(c.occupations[o.GetProvince()], o) {
			return fmt.Errorf("the occupation of %s did not change", o.GetProvince())
		}
		c.occupations[o.GetProvince()] = o
	}
	return nil
}

func (c *client) applySieges(d *pb.SiegeDelta) error {
	key := func(s *pb.Siege) string { return s.GetProvince() + " " + s.GetBesieger() }
	for _, x := range d.GetRemoved() {
		if _, ok := c.sieges[key(x)]; !ok {
			return fmt.Errorf("unknown siege %s ends", key(x))
		}
		delete(c.sieges, key(x))
	}
	for _, x := range d.GetSieges() {
		text := fmt.Sprint(x.GetProgress(), x.GetNeeded(), x.GetPace())
		if c.sieges[key(x)] == text {
			return fmt.Errorf("the siege %s did not change", key(x))
		}
		c.sieges[key(x)] = text
	}
	return nil
}

// fakeSieges is a list of sieges that changes at random.
type fakeSieges []world.Siege

func (f *fakeSieges) Sieges() iter.Seq[world.Siege] { return slices.Values(*f) }

// change starts, moves on or ends a siege of one of the provinces.
func (f *fakeSieges) change(random *rand.Rand, provinces []world.ProvinceID, nations int) {
	x := world.Siege{
		Province: provinces[random.IntN(len(provinces))], Besieger: world.NationID(1 + random.IntN(nations)), //nolint:gosec // Few.
		Progress: kernel.Tick(random.IntN(3)), Needed: 9, Pace: random.IntN(2) * 100,
	}
	i, found := slices.BinarySearchFunc(*f, x, func(a, b world.Siege) int {
		return cmp.Or(cmp.Compare(a.Province, b.Province), cmp.Compare(a.Besieger, b.Besieger))
	})
	switch {
	case !found:
		*f = slices.Insert(*f, i, x)
	case random.IntN(3) == 0:
		*f = slices.Delete(*f, i, i+1)
	default:
		(*f)[i] = x
	}
}

// fakeBlockades is the same for blockades.
type fakeBlockades []world.Blockade

func (f *fakeBlockades) Blockades() iter.Seq[world.Blockade] { return slices.Values(*f) }

func (f *fakeBlockades) change(random *rand.Rand, provinces []world.ProvinceID, nations int) {
	x := world.Blockade{
		Province: provinces[random.IntN(len(provinces))], Blockader: world.NationID(1 + random.IntN(nations)), Port: random.IntN(3) > 0, //nolint:gosec // Few.
	}
	i, found := slices.BinarySearchFunc(*f, x, func(a, b world.Blockade) int {
		return cmp.Or(cmp.Compare(a.Province, b.Province), cmp.Compare(a.Blockader, b.Blockader))
	})
	if found {
		*f = slices.Delete(*f, i, i+1)
	} else {
		*f = slices.Insert(*f, i, x)
	}
	if random.IntN(10) == 0 {
		*f = nil
	}
}

func (c *client) change(change *pb.HexChange) error {
	i := uint32(0)
	for pair := range slices.Chunk(change.GetStretches(), 2) {
		i += pair[0]
		for range pair[1] {
			before, ok := c.hexes[i]
			now := before
			now.visible, now.lastSeen = change.GetVisible(), change.GetLastSeenTick()
			if change.Owner != nil {
				if now.owner = change.GetOwner(); now.owner == before.owner {
					return fmt.Errorf("hex %d has the owner %q already", i, now.owner)
				}
			}
			if change.Occupier != nil {
				if now.occupier = change.GetOccupier(); now.occupier == before.occupier {
					return fmt.Errorf("hex %d has the occupier %q already", i, now.occupier)
				}
			}
			if !ok || now == before {
				return fmt.Errorf("hex %d changes from %v to %v", i, before, now)
			}
			c.hexes[i] = now
			delete(c.lastSeen, i)
			i++
		}
	}
	return nil
}

func (c *client) add(hexes []*pb.HexRun, towns []*pb.Town, units, lastSeen []*pb.Unit) error {
	for _, run := range hexes {
		for i, terrain := range run.GetTerrain() {
			at := run.GetRow()*world.Width + run.GetColumn() + uint32(i) //nolint:gosec // Below 54,000.
			if _, ok := c.hexes[at]; ok {
				return fmt.Errorf("hex %d is new twice", at)
			}
			c.hexes[at] = clientHex{terrain, run.GetProvince(), run.GetVisible(), run.GetLastSeenTick(), run.GetOwner(), run.GetOccupier()}
		}
	}
	for _, town := range towns {
		at := town.GetRow()*world.Width + town.GetColumn()
		if _, ok := c.hexes[at]; !ok || c.towns[at] {
			return fmt.Errorf("a town on hex %d, which is unknown or has one", at)
		}
		c.towns[at] = true
	}
	for _, u := range units {
		now := clientUnit{
			u.GetRow()*world.Width + u.GetColumn(), u.GetOwner(), u.GetType(), stepText(u.GetStep()), routeText(u.GetRoute()),
			orderText(u.GetOrder()), u.GetStance(), u.GetStrength(), moraleOf(u.Morale), u.GetRouted(), u.GetSupply(), u.GetAboard(),
			u.GetFullStrength(), u.GetLacksGoods(),
		}
		if own := now.owner == c.nation; own != (now.stance != 0) || own != (now.morale >= 0) || !own && (now.order != "" || now.strength > 4 || now.routed || now.supply != 0 || now.aboard != 0 || now.full != 0 || now.lacks) {
			return fmt.Errorf("nation %s gets %+v of %v", c.nation, now, u)
		}
		if old, ok := c.units[u.GetId()]; ok && old.owner == now.owner && old.kind == now.kind {
			return fmt.Errorf("unit %x is new twice", u.GetId())
		}
		c.units[u.GetId()] = now
	}
	for _, u := range lastSeen {
		at := u.GetRow()*world.Width + u.GetColumn()
		if h, ok := c.hexes[at]; !ok || h.visible || u.GetId() != 0 {
			return fmt.Errorf("unit %v is remembered on hex %v", u, h)
		}
		if u.GetStep() != nil || u.GetRoute() != nil || u.GetOrder() != nil || u.GetStance() != 0 ||
			u.GetStrength() != 0 || u.Morale != nil || u.GetFullStrength() != 0 || u.GetLacksGoods() {
			return fmt.Errorf("a remembered unit on its way: %v", u)
		}
		c.lastSeen[at] = append(c.lastSeen[at], clientUnit{hex: at, owner: u.GetOwner(), kind: u.GetType()})
	}
	return nil
}

// same reports whether two clients show the same.
func (c *client) same(d *client) bool {
	return c.tick == d.tick && c.nation == d.nation && maps.Equal(c.hexes, d.hexes) && maps.Equal(c.sieges, d.sieges) &&
		maps.Equal(c.towns, d.towns) && maps.Equal(c.units, d.units) &&
		maps.EqualFunc(c.lastSeen, d.lastSeen, slices.Equal[[]clientUnit]) && c.economy.same(d.economy) &&
		c.market.same(d.market) && c.technology.same(d.technology) && c.espionage.same(d.espionage) &&
		proto.Equal(c.warfare, d.warfare) && proto.Equal(c.reach, d.reach) &&
		proto.Equal(c.obligations, d.obligations) && proto.Equal(c.peace, d.peace) && proto.Equal(c.vassalages, d.vassalages) && proto.Equal(c.treaties, d.treaties) &&
		proto.Equal(c.congress, d.congress) && proto.Equal(c.blockades, d.blockades) &&
		proto.Equal(c.scoreboard, d.scoreboard) && proto.Equal(c.events, d.events) &&
		slices.EqualFunc(c.relations, d.relations, equalRelations) && slices.EqualFunc(c.minors, d.minors, equalMinors) &&
		maps.EqualFunc(c.occupations, d.occupations, func(a, b *pb.Occupation) bool { return proto.Equal(a, b) })
}

func newFeed(t testing.TB, v *Vision, nation world.NationID) *Feed {
	t.Helper()
	feed, ok := v.Feed(nation)
	if !ok {
		t.Fatalf("no feed for nation %d", nation)
	}
	return feed
}

// connection is a feed with the client at its other end.
type connection struct {
	client
	feed *Feed
}

func connect(t testing.TB, v *Vision, nation world.NationID) *connection {
	t.Helper()
	return &connection{feed: newFeed(t, v, nation)}
}

// receive takes the next message and compares the result with a fresh snapshot. It returns the delta,
// or nil if the message was a snapshot.
func (c *connection) receive(t testing.TB) *pb.ViewDelta {
	t.Helper()
	message := c.feed.Next()
	if err := c.apply(message); err != nil {
		t.Fatalf("tick %d: %v", c.feed.vision.tick, err)
	}
	var want client
	fresh := &pb.ServerMessage{Message: &pb.ServerMessage_ViewSnapshot{
		ViewSnapshot: snapshot(t, c.feed.vision, c.feed.nation),
	}}
	if err := want.apply(fresh); err != nil {
		t.Fatal(err)
	}
	if !c.same(&want) {
		t.Fatalf("tick %d: the client of nation %d does not have what a fresh snapshot has", c.tick, c.feed.nation)
	}
	return message.GetViewDelta()
}

// This is the check that task P3-04 asks for.
func TestDeltasEqualASnapshot(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(3, 7)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	const nations = 3
	somewhere := func() world.Hex { return at(random.IntN(50)-25, 100+random.IntN(50)) }
	var units []world.UnitID
	for i := range 60 {
		units = append(units, addUnit(t, w, world.NationID(i%nations+1), somewhere())) //nolint:gosec // At most 3.
	}
	params := ranges(3)
	v := start(w, params)
	marches := &fakeMarches{routes: map[world.UnitID]world.March{}}
	v.books.Marches = marches
	orders := &fakeOrders{}
	v.books.Orders = orders
	trades := &fakeMarket{random: random, reports: map[world.NationID]trade.Report{}}
	v.books.Market = trades
	v.readMarket()
	sieges := &fakeSieges{}
	v.books.Sieges = sieges
	blockades := &fakeBlockades{}
	v.books.Blockades = blockades
	var near []world.ProvinceID // The provinces around the units.
	for q := -25; q < 25; q += 5 {
		for r := 100; r < 150; r += 5 {
			id := w.Tile(at(q, r)).Province
			if p, _ := w.Province(id); !p.Sea && !slices.Contains(near, id) {
				near = append(near, id)
			}
		}
	}
	slices.Sort(near)
	// The world has no way yet to give away provinces or units or to change their type, so the
	// observation is changed.
	owners := observe(w, params, state{}).owners
	occupiers := observe(w, params, state{}).occupiers
	occupied, sieged := 0, 0
	changed := map[world.UnitID]seenUnit{}
	fought := map[world.UnitID][2]kernel.Quantity{} // Strength and morale.

	// Two connections for each nation, which receive at different times.
	var connections []*connection
	for i := range 2 * nations {
		connections = append(connections, connect(t, v, world.NationID(i%nations+1))) //nolint:gosec // At most 3.
	}
	deltas, late := 0, 0
	for tick := range 300 {
		if tick > 0 {
			skirmish(t, w, random, units)
			if random.IntN(3) == 0 {
				units = append(units, addUnit(t, w, 1+world.NationID(random.Uint32N(nations)), somewhere()))
			}
			if random.IntN(10) == 0 {
				p := w.Tile(somewhere()).Province
				if province, _ := w.Province(p); !province.Sea {
					owners[p] = world.NationID(random.Uint32N(nations + 1))
				}
			}
			if random.IntN(6) == 0 {
				p := near[random.IntN(len(near))]
				occupiers[p] = world.NationID(random.Uint32N(nations + 1))
			}
			if random.IntN(2) == 0 {
				sieges.change(random, near, nations)
			}
			if random.IntN(4) == 0 {
				blockades.change(random, near, nations)
			}
			if random.IntN(5) == 0 {
				kind := []string{worldtest.UnitType, "another_type"}[random.IntN(2)]
				changed[units[random.IntN(len(units))]] = seenUnit{1 + world.NationID(random.Uint32N(nations)), kind}
			}
			marches.change(t, w, random, units, kernel.Tick(tick))
			if random.IntN(3) > 0 {
				trades.change()
			}
			next := observe(w, params, state{})
			v.readMarches(next.units)
			orders.change(random, units)
			v.readOrders(next.units)
			copy(next.owners, owners)
			copy(next.occupiers, occupiers)
			for range 5 {
				fought[units[random.IntN(len(units))]] = [2]kernel.Quantity{1 + kernel.Quantity(random.Int64N(9)), kernel.Quantity(random.Int64N(5))}
			}
			for i := range next.units {
				next.units[i].Strength, next.units[i].FullStrength = 9, 9
				if f, ok := fought[next.units[i].ID]; ok {
					next.units[i].Strength, next.units[i].Morale = f[0], f[1]
				}
				if u, ok := changed[next.units[i].ID]; ok {
					next.units[i].Owner, next.units[i].Type = u.owner, u.kind
				}
			}
			v.advance(kernel.Tick(tick), next)
		}
		for i, c := range connections {
			if i >= nations && random.IntN(8) != 0 {
				continue
			}
			behind := tick - int(c.tick)
			if d := c.receive(t); d != nil {
				deltas++
				sieged += len(d.GetSieges().GetSieges()) + len(d.GetSieges().GetRemoved())
				for _, change := range d.GetChangedHexes() {
					if change.Occupier != nil {
						occupied++
					}
				}
				if behind > 1 {
					late++
				}
			}
			switch random.IntN(60) {
			case 0: // The player connects again.
				connections[i] = connect(t, v, c.feed.nation)
			case 1: // A message is lost.
				c.feed.Next()
				c.feed.Reset()
			}
		}
	}
	if marches.followed < 100 {
		t.Errorf("only %d units went along their route", marches.followed)
	}
	if occupied < 20 || sieged < 100 {
		t.Errorf("only %d changes of an occupier and %d of a siege", occupied, sieged)
	}
	if deltas < 500 || late < 50 {
		t.Errorf("%d deltas, %d of them over several ticks, so this tests little", deltas, late)
	}
}

func TestSequenceNumbers(t *testing.T) {
	w := worldtest.New()
	v := start(w, ranges(2))
	c, other := connect(t, v, 1), connect(t, v, 1)
	check := func(when string, c *connection, delta *pb.ViewDelta, isDelta bool, sequence uint32) {
		t.Helper()
		if (delta != nil) != isDelta || c.sequence != sequence {
			t.Errorf("%s: number %d, a delta: %v; want %d, %v", when, c.sequence, delta != nil, sequence, isDelta)
		}
	}
	check("first message", c, c.receive(t), false, 1)
	v.Update(1)
	delta := c.receive(t)
	check("next message", c, delta, true, 2)
	if want := (&pb.ViewDelta{Sequence: 2, Tick: 1}); !proto.Equal(delta, want) {
		t.Errorf("nothing changed, but the delta is %v", delta)
	}
	check("no update in between", c, c.receive(t), true, 3)
	check("another connection", other, other.receive(t), false, 1)
	c.feed.Reset()
	check("after a reset", c, c.receive(t), false, 4)
	check("after that", c, c.receive(t), true, 5)

	for _, nation := range []world.NationID{0, 17} {
		if feed, ok := v.Feed(nation); ok || feed != nil {
			t.Errorf("nation %d has a feed", nation)
		}
	}
}

// What was sent, and to how many clients, must not reach the state of the match.
func TestFeedsAreNotState(t *testing.T) {
	t.Parallel()
	loop, s := newMatch(t)
	quiet, _ := newMatch(t)
	feed := newFeed(t, s.Vision(), 1)
	for range 20 {
		steps(t, loop, 1)
		steps(t, quiet, 1)
		feed.Next()
		newFeed(t, s.Vision(), 2).Next()
		if hash(t, loop) != hash(t, quiet) {
			t.Fatal("the hash depends on what clients were sent")
		}
	}
}

// A unit that dies in view and one that walks out of it must look the same, whether or not its hex goes
// dark in the same tick.
func TestRemovalDoesNotTellDeath(t *testing.T) {
	for _, dark := range []bool{false, true} {
		play := func(dies bool) (*pb.ViewDelta, uint64) {
			w := worldtest.New()
			scout := addUnit(t, w, 1, far)
			enemy := addUnit(t, w, 2, at(101, 142))
			v := start(w, ranges(2))
			c := connect(t, v, 1)
			c.receive(t)
			id := visibleIDs(t, v, 1)[enemy]
			if dies {
				removeUnit(t, w, enemy)
			} else {
				moveUnit(t, w, enemy, at(150, 142))
			}
			if dark {
				moveUnit(t, w, scout, at(98, 142))
			}
			v.Update(1)
			return c.receive(t), id
		}
		died, id := play(true)
		left, _ := play(false)
		if died == nil || !proto.Equal(died, left) {
			t.Errorf("dark %v: %v if the unit dies, %v if it leaves", dark, died, left)
		}
		if !slices.Equal(died.GetRemovedUnits(), []uint64{id}) || (len(died.GetLastSeenUnits()) == 1) != dark {
			t.Errorf("dark %v: removed %v and remembered %v", dark, died.GetRemovedUnits(), died.GetLastSeenUnits())
		}
	}
}

// Equal units that go together must not be listed by age.
func TestDeltaListsAreInRandomOrder(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	var army []world.UnitID
	for range 20 {
		army = append(army, addUnit(t, w, 2, far))
	}
	v := start(w, ranges(2))
	c := connect(t, v, 1)
	c.receive(t)
	for tick, to := range []world.Hex{at(101, 142), at(120, 142)} {
		for _, id := range army {
			moveUnit(t, w, id, to)
		}
		v.Update(kernel.Tick(tick + 1))
		delta := c.receive(t)
		ids := slices.Clone(delta.GetRemovedUnits())
		for _, move := range delta.GetMovedUnits() {
			ids = append(ids, move.GetId())
		}
		if len(ids) != len(army) || !slices.IsSorted(ids) {
			t.Errorf("tick %d: IDs %v", tick+1, ids)
		}
	}
}

func TestSnapshotIfSmaller(t *testing.T) {
	w := worldtest.New()
	var army []world.UnitID
	for range 5000 {
		army = append(army, addUnit(t, w, 1, at(5, 142)))
	}
	v := start(w, ranges(0))
	c := connect(t, v, 1)
	c.receive(t)
	// Larger than one byte for each known hex, but still smaller than a snapshot.
	for _, id := range army[:v.nations[1].known/8+1] {
		removeUnit(t, w, id)
	}
	v.Update(1)
	if c.receive(t) == nil {
		t.Error("a snapshot, although a delta is smaller")
	}
	for _, id := range army[v.nations[1].known/8+1:] {
		removeUnit(t, w, id)
	}
	v.Update(2)
	if c.receive(t) != nil {
		t.Error("a delta, although a snapshot is smaller")
	}
	v.Update(3)
	if c.receive(t) == nil {
		t.Error("a snapshot, although nothing changed")
	}
}

// The log forgets old changes. Only a client that is far behind may notice.
func TestLogIsLimited(t *testing.T) {
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	v := start(w, ranges(20))
	current, slow := connect(t, v, 1), connect(t, v, 1)
	current.receive(t)
	slow.receive(t)
	log := &v.nations[1].log
	for tick := 1; log.dropped == 0; tick++ {
		moveUnit(t, w, scout, at(100+40*(tick%2), 142))
		v.Update(kernel.Tick(tick))
		if current.receive(t) == nil {
			t.Fatalf("tick %d: a client that is up to date gets a snapshot", tick)
		}
		if len(log.entries) > 2*logSize {
			t.Fatalf("tick %d: the log has %d entries", tick, len(log.entries))
		}
	}
	if slow.receive(t) != nil {
		t.Error("a delta for a client that is too far behind")
	}
}

// Both ways to count the known hexes must agree, because a snapshot is judged by it.
func TestKnownHexesAreCounted(t *testing.T) {
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	v := start(w, ranges(3))
	moveUnit(t, w, scout, at(110, 142))
	v.Update(1)
	for _, sight := range []int{1, 3} {
		restored, err := Restore(w, ranges(sight), v.AppendMemory(nil))
		if err != nil {
			t.Fatal(err)
		}
		for id, s := range restored.nations {
			if s == nil {
				continue
			}
			want := len(s.knownHexes())
			if s.known != want || v.nations[id].known != want {
				t.Fatalf("nation %d knows %d hexes, counted %d and %d", id, want, v.nations[id].known, s.known)
			}
		}
	}
}

// fakeOrders holds made-up orders of units, by ID.
type fakeOrders struct{ list []world.Order }

func (f *fakeOrders) Orders() iter.Seq[world.Order] { return slices.Values(f.list) }

func (f *fakeOrders) set(o world.Order) {
	i, ok := slices.BinarySearchFunc(f.list, o.Unit, func(a world.Order, id world.UnitID) int { return cmp.Compare(a.Unit, id) })
	if ok {
		f.list[i] = o
	} else {
		f.list = slices.Insert(f.list, i, o)
	}
}

// change gives some units another order, or none. Targets are any numbers and any units.
func (f *fakeOrders) change(random *rand.Rand, units []world.UnitID) {
	for _, id := range units {
		if random.IntN(6) != 0 {
			continue
		}
		o := world.Order{Unit: id, Stance: world.Stance(1 + random.UintN(3)), Kind: world.OrderKind(random.UintN(uint(world.OrderKinds)))} //nolint:gosec // Small.
		switch o.Kind {
		case world.OrderAttack:
			o.Enemy = 1 + random.Uint64N(5)
		case world.OrderPatrol:
			o.Points = []world.Hex{at(random.IntN(5), 9), at(random.IntN(5), 9)}
		case world.OrderGuard:
			o.Goal = at(random.IntN(5), 9)
			if random.IntN(2) == 0 {
				o.Ward = units[random.IntN(len(units))]
			}
		default:
			o.Goal = at(random.IntN(5), 9)
		}
		f.set(o)
	}
}

// fakeMarches holds made-up routes of units.
type fakeMarches struct {
	routes   map[world.UnitID]world.March
	followed int // How often a unit went along its route.
}

func (f *fakeMarches) Marches() iter.Seq[world.March] {
	return func(yield func(world.March) bool) {
		for _, id := range slices.Sorted(maps.Keys(f.routes)) {
			if !yield(f.routes[id]) {
				return
			}
		}
	}
}

// change starts, ends and goes along some marches.
func (f *fakeMarches) change(t testing.TB, w *world.World, random *rand.Rand, units []world.UnitID, tick kernel.Tick) {
	t.Helper()
	for _, id := range units {
		u, ok := w.Unit(id)
		if !ok {
			continue // Its march stays, as that of no unit.
		}
		march, on := f.routes[id]
		switch {
		case on && random.IntN(3) == 0 && u.Hex.Distance(march.Route[0]) == 1:
			moveUnit(t, w, id, march.Route[0])
			f.followed++
			if march.Route = march.Route[1:]; len(march.Route) == 0 {
				delete(f.routes, id)
				continue
			}
			march.From, march.To = tick, tick+3
			f.routes[id] = march
		case on && random.IntN(10) == 0:
			delete(f.routes, id)
		case random.IntN(8) == 0:
			var route []world.Hex
			for at := u.Hex; len(route) < 1+random.IntN(4); {
				next := at.Neighbours()
				at = next[random.IntN(len(next))]
				route = append(route, at)
			}
			f.routes[id] = world.March{Unit: id, From: tick, To: tick + 3, Route: route}
		}
	}
}
