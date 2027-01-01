package vision

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file writes the journals. It compares the parts of the view of each nation with those of the update before, like
// the alerts of the client do, so whatever a view hides is hidden here too. A part that did not change is the same
// object, so most ticks cost almost nothing.

// News is what happened since the last call, which the view of a nation shows only by its results. A call forgets it, so
// it is no part of the state: vision takes it at the end of every tick. A nation learns only of its own.
type News interface {
	// Acts returns what the standing orders did.
	Acts() []orders.Act
	Deals() []trade.Deal
	// Ended returns the units that are gone, and why.
	Ended() []military.Ended
	// Strikes returns who struck whom in the round of combat of this tick, if there was one. It is secret, see fights.go.
	Strikes() []military.Strike
}

// highUnrest is from how many points of unrest on a nation should hear of it. It is what the client calls high, and half
// of what makes a province rebel.
const highUnrest = 50

// pages are the parts of a view that a journal is written from.
type pages struct {
	economy     *pb.Economy
	technology  *pb.Technology
	espionage   *pb.Espionage
	contracts   []*pb.Contract
	sieges      []*pb.Siege
	standing    *pb.StandingOrders
	warfare     *pb.Warfare
	occupations []*pb.Occupation
	obligations *pb.Obligations
	relations   []*pb.Relation
	treaties    *pb.Treaties
	peace       *pb.PeaceTalks
	minors      []*pb.MinorNation
	vassalages  *pb.Vassalages
	eliminated  []*pb.EliminatedNation
	congress    *pb.Congress
	blockades   *pb.Blockades
	market      *pb.Market
	events      *pb.HistoricalEvents
}

func (v *Vision) pages(s *sight) pages {
	return pages{
		s.economy, s.technology, s.espionage, s.contracts, s.sieges, s.standing, s.warfare, s.occupations,
		s.obligations, s.relations, s.treaties, s.peace, s.minors, v.vassalages, v.eliminated, s.congress, s.blockades, s.market,
		s.events,
	}
}

// openJournals makes the views as they are now the ones to compare the next with.
func (v *Vision) openJournals() {
	for _, s := range v.nations {
		if s != nil && !s.minor {
			s.read = v.pages(s)
		}
	}
}

// writeJournals writes down what this update changed. Before Follow there is nothing to compare.
func (v *Vision) writeJournals() {
	if v.books.Economy == nil {
		return
	}
	acts, deals := map[world.NationID][]orders.Act{}, map[world.NationID][]trade.Deal{} // For lookup only.
	if v.books.News != nil {
		for _, a := range v.books.News.Acts() {
			acts[a.Nation] = append(acts[a.Nation], a)
		}
		for _, d := range v.books.News.Deals() {
			deals[d.Nation] = append(deals[d.Nation], d)
		}
	}
	for i, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		id := world.NationID(i) //nolint:gosec // An index.
		if v.tick%kernel.Tick(kernel.Governance) == 0 {
			s.journal.prune(v.tick)
		}
		now := v.pages(s)
		c := chronicle{
			v: v, s: s, own: v.nationKey(id),
			old: &s.read, now: &now, acts: acts[id],
		}
		if c.annexations(); !c.annexedNow(c.own) {
			c.write(deals[id])
		}
		s.read = now
	}
	v.writeUnits()
}

// chronicle writes the journal of one nation in one update.
type chronicle struct {
	v        *Vision
	s        *sight
	own      string // The key of the nation.
	old, now *pages
	acts     []orders.Act
}

func (c *chronicle) note(about About) { c.s.journal.note(c.v.tick, about, 0, 0) }

func (c *chronicle) write(deals []trade.Deal) {
	c.eliminations()
	c.economy()
	c.technology()
	c.spies()
	c.sieges()
	c.blockades()
	c.raids()
	c.towns()
	c.contracts()
	c.rules()
	c.minors()
	c.wars()
	c.duties()
	c.talks()
	c.treaties()
	c.vassals()
	c.congress()
	c.history()
	for _, d := range deals {
		about := About{Kind: GoodsSold, Thing: string(d.Good)}
		if d.Bought {
			about.Kind = GoodsBought
		}
		c.s.journal.note(c.v.tick, about, 0, int64(d.Quantity))
	}
}

// last writes that something that lasts begins or ends, if that changed.
func (c *chronicle) last(before, now bool, about About) {
	switch {
	case before == now:
	case now:
		c.s.journal.begin(c.v.tick, about, 0)
	default:
		c.s.journal.end(c.v.tick, about)
	}
}

// economy writes about provinces, workers, buildings and money.
func (c *chronicle) economy() {
	old, now := c.old.economy, c.now.economy
	if old == now || old == nil || now == nil {
		return
	}
	stage := func(kind EntryKind, is pb.SolvencyStage) {
		c.last(old.GetFinances().GetStage() == is, now.GetFinances().GetStage() == is, About{Kind: kind})
	}
	stage(Insolvency, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT)
	stage(Bankruptcy, pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT)

	if raised := liquidated(now); raised > 0 && liquidated(old) == 0 { // The flows of a minute are there for a minute.
		c.s.journal.note(c.v.tick, About{Kind: Liquidated}, 0, raised)
	}

	had, has := old.GetProvinces(), now.GetProvinces()
	for len(had)+len(has) > 0 {
		switch {
		case len(has) == 0 || len(had) > 0 && compareProvinces(had[0], has[0]) < 0:
			c.lostProvince(had[0])
			had = had[1:]
		case len(had) == 0 || compareProvinces(had[0], has[0]) > 0:
			c.note(About{Kind: ProvinceGained, Province: has[0].GetProvince()})
			c.moods(nil, has[0])
			has = has[1:]
		default:
			if had[0] != has[0] {
				c.moods(had[0], has[0])
				c.works(had[0], has[0])
			}
			had, has = had[1:], has[1:]
		}
	}
}

// liquidated returns the money that the last minute brought from a liquidation.
func liquidated(e *pb.Economy) int64 {
	for _, f := range e.GetFlows() {
		if f.GetReason() == pb.FlowReason_FLOW_REASON_LIQUIDATION {
			return f.GetGained()
		}
	}
	return 0
}

// eliminations are public. An annexation has its own entry.
func (c *chronicle) eliminations() {
	for _, x := range c.now.eliminated[len(c.old.eliminated):] {
		if nation := x.GetNation(); nation != c.own && !c.annexedNow(nation) {
			c.note(About{Kind: NationEliminated, Nation: nation})
		}
	}
}

// lostProvince names who held the town before, if anybody did.
func (c *chronicle) lostProvince(p *pb.ProvinceEconomy) {
	c.moods(p, nil)
	about := About{Kind: ProvinceLost, Province: p.GetProvince()}
	for _, o := range c.old.occupations {
		if o.GetProvince() == about.Province && !o.GetOccupying() {
			about.Nation = o.GetNation()
		}
	}
	c.note(about)
}

func (c *chronicle) moods(old, now *pb.ProvinceEconomy) {
	key := cmp.Or(old.GetProvince(), now.GetProvince())
	fed := pb.HungerStage_HUNGER_STAGE_FED
	c.last(old.GetHunger() > fed, now.GetHunger() > fed, About{Kind: Hunger, Province: key})
	c.last(old.GetUnrest() >= highUnrest, now.GetUnrest() >= highUnrest, About{Kind: Unrest, Province: key})
}

// works writes about what was finished in a province.
func (c *chronicle) works(old, now *pb.ProvinceEconomy) {
	if grown := len(now.GetBuildings()) - len(old.GetBuildings()); grown > 0 {
		for _, q := range old.GetQueue() {
			if grown > 0 && !slices.ContainsFunc(now.GetQueue(), func(x *pb.Construction) bool { return x.GetId() == q.GetId() }) {
				c.note(About{Kind: BuildingFinished, Thing: q.GetBuilding()})
				grown--
			}
		}
	}
	train := func(level pb.WorkerLevel, before, after *pb.Training, had, has int64) {
		if n := int64(before.GetWorkers()) - int64(after.GetWorkers()); n > 0 && has > had {
			c.s.journal.note(c.v.tick, About{Kind: WorkersTrained, Topic: uint8(level)}, 0, n) //nolint:gosec // 1 or 2.
		}
	}
	train(pb.WorkerLevel_WORKER_LEVEL_ARTISAN, old.GetArtisanTraining(), now.GetArtisanTraining(), old.GetArtisans(), now.GetArtisans())
	train(pb.WorkerLevel_WORKER_LEVEL_MASTER, old.GetMasterTraining(), now.GetMasterTraining(), old.GetMasters(), now.GetMasters())
	if old.GetSurvey().GetFinished() || !now.GetSurvey().GetFinished() {
		return
	}
	for _, d := range now.GetDeposits() {
		if !slices.ContainsFunc(old.GetDeposits(), func(x *pb.ProvinceDeposit) bool {
			return x.GetGood() == d.GetGood() && x.GetColumn() == d.GetColumn() && x.GetRow() == d.GetRow()
		}) {
			c.note(About{Kind: SurveyFind, Province: now.GetProvince(), Thing: d.GetGood()})
		}
	}
}

func (c *chronicle) technology() {
	if old, now := c.old.technology, c.now.technology; old != nil && old != now {
		for _, key := range now.GetKnown() {
			if !slices.Contains(old.GetKnown(), key) {
				c.note(About{Kind: TechnologyLearned, Thing: key})
			}
		}
	}
}

// spies writes about the new reports, whose numbers only go up.
func (c *chronicle) spies() {
	if c.old.espionage == c.now.espionage || c.old.espionage == nil {
		return
	}
	last := uint32(0)
	for _, r := range c.old.espionage.GetReports() {
		last = max(last, r.GetNumber())
	}
	for _, r := range c.now.espionage.GetReports() {
		if r.GetNumber() <= last {
			continue
		}
		if r.GetOutcome() == pb.SpyOutcome_SPY_OUTCOME_CAUGHT {
			c.note(About{Kind: SpyCaught, Nation: r.GetNation(), Province: r.GetProvince()})
			continue
		}
		c.note(About{
			Kind: MissionDone, Nation: r.GetNation(), Province: r.GetProvince(), Thing: r.GetTechnology(),
			Topic: uint8(r.GetMission()), Reason: uint8(r.GetOutcome()), //nolint:gosec // Both are small.
		})
		if r.GetCaptured() {
			c.note(About{Kind: SpyLost, Nation: r.GetNation()})
		}
	}
}

// sieges writes about those of others. A siege goes on under another name if the capital moves meanwhile.
func (c *chronicle) sieges() {
	begun, ended := changes(c.old.sieges, c.now.sieges, compareViewSieges, func(_, _ *pb.Siege) bool { return true })
	for _, x := range ended {
		c.last(true, false, siegeOf(x, c.old.economy))
	}
	for _, x := range begun {
		if x.GetBesieger() != c.own {
			c.last(false, true, siegeOf(x, c.now.economy))
		}
	}
	if c.old.economy == c.now.economy {
		return
	}
	for _, x := range c.old.sieges {
		was, is := siegeOf(x, c.old.economy), siegeOf(x, c.now.economy)
		if _, goes := slices.BinarySearchFunc(c.now.sieges, x, compareViewSieges); goes && was != is && x.GetBesieger() != c.own {
			c.last(true, false, was)
			c.last(false, true, is)
		}
	}
}

// blockades writes about those of its own ports.
func (c *chronicle) blockades() {
	if c.old.blockades == c.now.blockades {
		return
	}
	begun, ended := changes(c.old.blockades.GetBlockades(), c.now.blockades.GetBlockades(), compareBlockades, equalBlockades)
	about := func(x *pb.Blockade) About {
		return About{Kind: PortBlockaded, Nation: x.GetBlockader(), Province: x.GetProvince()}
	}
	for _, x := range ended {
		c.last(true, false, about(x))
	}
	for _, x := range begun {
		if x.GetBlockader() != c.own {
			c.last(false, true, about(x))
		}
	}
}

// raids writes about the new ones, whose numbers only go up.
func (c *chronicle) raids() {
	if c.old.market == c.now.market || c.old.market == nil {
		return
	}
	last := uint32(0)
	for _, r := range c.old.market.GetRaids() {
		last = max(last, r.GetNumber())
	}
	for _, r := range c.now.market.GetRaids() {
		if r.GetNumber() <= last {
			continue
		}
		about := About{Kind: CargoCaptured, Thing: r.GetGood()}
		if r.GetLost() {
			about.Kind, about.Nation = CargoLost, r.GetRaider()
		}
		c.s.journal.note(c.v.tick, about, 0, r.GetAmount())
	}
}

// siegeOf returns what to write about a siege. The economy is that of the same view, which says whether the town is the
// capital.
func siegeOf(x *pb.Siege, e *pb.Economy) About {
	about := About{Kind: TownBesieged, Nation: x.GetBesieger(), Province: x.GetProvince()}
	at, ok := slices.BinarySearchFunc(e.GetProvinces(), about.Province, func(p *pb.ProvinceEconomy, key string) int {
		return compareProvinces(p, &pb.ProvinceEconomy{Province: key})
	})
	if ok && e.GetProvinces()[at].GetConnection() == pb.Connection_CONNECTION_CAPITAL {
		about.Kind = CapitalBesieged
	}
	return about
}

// towns writes about those that change hands, as far as the nation has a part in it.
func (c *chronicle) towns() {
	changed, gone := changes(c.old.occupations, c.now.occupations, compareOccupations, func(a, b *pb.Occupation) bool {
		return a.GetNation() == b.GetNation() && a.GetOccupying() == b.GetOccupying()
	})
	for _, o := range changed {
		kind := TownLost
		if o.GetOccupying() {
			kind = TownTaken
		}
		c.note(About{Kind: kind, Province: o.GetProvince(), Nation: o.GetNation()})
	}
	for _, o := range gone {
		ours := slices.ContainsFunc(c.now.economy.GetProvinces(), func(p *pb.ProvinceEconomy) bool { return p.GetProvince() == o.GetProvince() })
		if ours == o.GetOccupying() { // It ended with the transfer, which is an event of the province.
			continue
		}
		kind := TownBack
		if o.GetOccupying() {
			kind = TownLeft
		}
		c.note(About{Kind: kind, Province: o.GetProvince(), Nation: o.GetNation()})
	}
}

func (c *chronicle) contracts() {
	reason := func(x *pb.Contract) uint8 {
		if x.GetPays() {
			return OwnDebt
		}
		return OwedToUs
	}
	changed, gone := changes(c.old.contracts, c.now.contracts, compareContracts, func(a, b *pb.Contract) bool {
		return a.GetDefaulted() == b.GetDefaulted()
	})
	for _, x := range changed {
		if x.GetDefaulted() {
			c.note(About{Kind: LoanDefault, Nation: x.GetNation(), Reason: reason(x)})
		}
	}
	for _, x := range gone {
		if !x.GetLoan() && x.GetLateSinceTick() != 0 {
			c.note(About{Kind: SubsidyStopped, Nation: x.GetNation(), Reason: reason(x)})
		}
	}
}

// rules writes about the standing orders that fail, and those that acted. Answers to other nations are written with what
// they brought.
func (c *chronicle) rules() {
	if old, now := c.old.standing, c.now.standing; old != now {
		failing := func(r *pb.StandingRule) (About, bool) {
			outcome := orders.Outcome(r.GetOutcome()) //nolint:gosec // The numbers are the same.
			about := aboutRule(r)
			about.Kind, about.Reason = RuleFailed, uint8(outcome)
			return about, r.GetOn() && outcome.Failed()
		}
		var before, after []About
		for _, r := range old.GetRules() {
			if about, ok := failing(r); ok {
				before = append(before, about)
			}
		}
		for _, r := range now.GetRules() {
			if about, ok := failing(r); ok {
				after = append(after, about)
			}
		}
		for _, about := range before {
			c.last(true, slices.Contains(after, about), about)
		}
		for _, about := range after {
			c.last(slices.Contains(before, about), true, about)
		}
	}
	for _, a := range c.acts {
		if a.Kind == orders.KindAnswerCalls && a.Reply == orders.Agree {
			c.note(About{Kind: WarJoined, Nation: c.v.nationKey(a.Other), Enemy: c.v.nationKey(a.Enemy), Rule: a.Rule})
			continue
		}
		if a.Kind == orders.KindAnswerProposals && a.Reply == orders.Agree {
			c.note(About{Kind: TreatySigned, Nation: c.v.nationKey(a.Other), Rule: a.Rule})
			continue
		}
		about := About{Rule: a.Rule, Topic: uint8(a.Kind), Nation: c.v.nationKey(a.Other)}
		for _, r := range c.now.standing.GetRules() {
			if r.GetRule() == a.Rule {
				about.Thing, about.Province = aboutRule(r).Thing, aboutRule(r).Province
			}
		}
		about.Kind = RuleActed
		c.note(about)
	}
}

// aboutRule says what a rule is about, without a reason.
func aboutRule(r *pb.StandingRule) About {
	about := About{Rule: r.GetRule()}
	kind := orders.Kind(0)
	switch k := r.GetKind().(type) {
	case *pb.StandingRule_TrainWorkers:
		kind, about.Province = orders.KindTrainWorkers, k.TrainWorkers.GetProvince()
	case *pb.StandingRule_Buy:
		kind, about.Thing = orders.KindBuy, k.Buy.GetGood()
	case *pb.StandingRule_Sell:
		kind, about.Thing = orders.KindSell, k.Sell.GetGood()
	case *pb.StandingRule_Build:
		kind, about.Province = orders.KindBuild, k.Build.GetProvince()
	case *pb.StandingRule_Recruit:
		kind, about.Province, about.Thing = orders.KindRecruit, k.Recruit.GetProvince(), k.Recruit.GetUnit()
	case *pb.StandingRule_Stance:
		kind, about.Province = orders.KindStance, k.Stance.GetScope().GetProvince()
	case *pb.StandingRule_FallBack:
		kind, about.Province = orders.KindFallBack, k.FallBack.GetScope().GetProvince()
	case *pb.StandingRule_AnswerProposals:
		kind = orders.KindAnswerProposals
	case *pb.StandingRule_AnswerCalls:
		kind = orders.KindAnswerCalls
	}
	about.Topic = uint8(kind)
	return about
}

func (c *chronicle) minors() {
	if len(c.old.minors) == 0 {
		return
	}
	for _, m := range c.now.minors {
		at, ok := slices.BinarySearchFunc(c.old.minors, m, compareMinors)
		if !ok || c.old.minors[at] == m {
			continue // The nation has just learnt of it, or nothing changed.
		}
		old := c.old.minors[at]
		if m.GetUnpaid() && !old.GetUnpaid() {
			c.note(About{Kind: SubsidyStopped, Nation: m.GetNation(), Reason: OwnDebt})
		}
		if m.GetFate() == old.GetFate() {
			continue
		}
		switch m.GetFate() {
		case pb.MinorFate_MINOR_FATE_JOINED_VIEWER:
			c.note(About{Kind: MinorJoined, Nation: m.GetNation()})
		case pb.MinorFate_MINOR_FATE_JOINED_OTHER:
			c.note(About{Kind: MinorLost, Nation: m.GetNation()})
		}
	}
}

// gone reports whether a nation exists no more, as far as the nation of the journal knows.
func (c *chronicle) gone(nation string) bool {
	return c.annexedNow(nation) || slices.ContainsFunc(c.now.minors, func(m *pb.MinorNation) bool {
		return m.GetNation() == nation && m.GetFate() != pb.MinorFate_MINOR_FATE_UNSPECIFIED
	})
}

func (c *chronicle) annexedNow(nation string) bool {
	return slices.ContainsFunc(c.now.vassalages.GetAnnexed(), func(x *pb.AnnexedNation) bool { return x.GetNation() == nation })
}

// enemyIn returns who fights a nation in a war, or nothing.
func enemyIn(w *pb.War, nation string) string {
	switch nation {
	case w.GetAggressor():
		return w.GetDefender()
	case w.GetDefender():
		return w.GetAggressor()
	}
	return ""
}

// atWar reports whether two nations fight.
func (p *pages) atWar(a, b string) bool {
	return slices.ContainsFunc(p.warfare.GetWars(), func(w *pb.War) bool { return enemyIn(w, a) == b })
}

func (c *chronicle) newWar(nation string) bool {
	return c.now.atWar(c.own, nation) && !c.old.atWar(c.own, nation)
}

func (c *chronicle) wars() {
	if c.old.warfare == c.now.warfare {
		return
	}
	for _, w := range c.now.warfare.GetWars() {
		enemy := enemyIn(w, c.own)
		switch {
		case enemy == "" || !c.newWar(enemy):
		case w.GetDefender() == c.own:
			c.note(About{Kind: WarDeclared, Nation: enemy})
		case !slices.ContainsFunc(c.acts, func(a orders.Act) bool {
			return a.Kind == orders.KindAnswerCalls && c.v.nationKey(a.Enemy) == enemy
		}):
			c.note(About{Kind: WarJoined, Enemy: enemy})
		}
	}
	for _, w := range c.old.warfare.GetWars() {
		if enemy := enemyIn(w, c.own); enemy != "" && !c.now.atWar(c.own, enemy) && !c.gone(enemy) {
			c.note(About{Kind: PeaceMade, Nation: enemy})
		}
	}
}

func hasNotice(p *pages, nation string) bool {
	return slices.ContainsFunc(p.obligations.GetNotices(), func(n *pb.WarNotice) bool { return !n.GetGiven() && n.GetNation() == nation })
}

// duties writes about the notices of war and the calls to arms that the nation received.
func (c *chronicle) duties() {
	if c.old.obligations == c.now.obligations {
		return
	}
	for _, n := range c.now.obligations.GetNotices() {
		if !n.GetGiven() && !hasNotice(c.old, n.GetNation()) {
			c.note(About{Kind: WarNotice, Nation: n.GetNation()})
		}
	}
	has := func(p *pages, call *pb.CallToWar) bool {
		return slices.ContainsFunc(p.obligations.GetCalls(), func(x *pb.CallToWar) bool {
			return x.GetReceived() && x.GetNation() == call.GetNation() && x.GetEnemy() == call.GetEnemy()
		})
	}
	for _, x := range c.old.obligations.GetCalls() {
		if !x.GetReceived() || has(c.now, x) {
			continue
		}
		about := About{Kind: CallWaiting, Nation: x.GetNation(), Enemy: x.GetEnemy()}
		c.last(true, false, about)
		if c.v.tick >= kernel.Tick(x.GetUntilTick()) && !c.now.atWar(c.own, x.GetEnemy()) {
			about.Kind = CallMissed
			c.note(about)
		}
	}
	for _, x := range c.now.obligations.GetCalls() {
		if x.GetReceived() {
			c.last(has(c.old, x), true, About{Kind: CallWaiting, Nation: x.GetNation(), Enemy: x.GetEnemy()})
		}
	}
}

// talks writes about the peace conferences on the nation and on its enemies.
func (c *chronicle) talks() {
	if c.old.peace == c.now.peace {
		return
	}
	find := func(p *pages, nation string) *pb.PeaceConference {
		for _, x := range p.peace.GetConferences() {
			if x.GetNation() == nation {
				return x
			}
		}
		return nil
	}
	for _, x := range c.now.peace.GetConferences() {
		old := find(c.old, x.GetNation())
		switch {
		case x.GetNation() == c.own && old == nil:
			c.note(About{Kind: ConferenceOpened})
		case x.GetNation() == c.own:
			if !sameDemands(old, x) {
				c.note(About{Kind: DemandsChanged})
			}
		case old == nil && !hasParty(x, c.own):
			if points := c.now.points(x.GetNation()); points.GetOwn() > points.GetOther() {
				c.note(About{Kind: ConferenceOpen, Nation: x.GetNation()})
			}
		}
	}
	for _, x := range c.old.peace.GetConferences() {
		if find(c.now, x.GetNation()) != nil {
			continue
		}
		reason := c.howItEnded(x)
		switch {
		case reason == 0:
		case x.GetNation() == c.own:
			c.note(About{Kind: ConferenceLost})
		default:
			c.note(About{Kind: ConferenceOver, Nation: x.GetNation(), Reason: reason})
		}
	}
}

func (p *pages) points(enemy string) *pb.WarPoints {
	for _, x := range p.peace.GetPoints() {
		if x.GetNation() == enemy {
			return x
		}
	}
	return nil
}

func hasParty(x *pb.PeaceConference, nation string) bool {
	return slices.ContainsFunc(x.GetParties(), func(p *pb.ConferenceParty) bool { return p.GetNation() == nation })
}

// sameDemands leaves out what would become of the demands, which changes with the war.
func sameDemands(a, b *pb.PeaceConference) bool {
	return slices.EqualFunc(a.GetParties(), b.GetParties(), func(x, y *pb.ConferenceParty) bool {
		return x.GetNation() == y.GetNation() && x.GetMoney() == y.GetMoney() &&
			slices.EqualFunc(x.GetProvinces(), y.GetProvinces(), func(p, q *pb.ProvinceDemand) bool { return p.GetProvince() == q.GetProvince() })
	})
}

// howItEnded returns 0 if it was the doing of the nation itself.
func (c *chronicle) howItEnded(x *pb.PeaceConference) uint8 {
	nation, others, fighting := x.GetNation(), 0, false
	for _, p := range x.GetParties() {
		if p.GetNation() != c.own {
			others++
			fighting = fighting || c.now.atWar(p.GetNation(), nation)
		}
	}
	switch {
	case nation == c.own || !c.now.atWar(c.own, nation):
		if fighting {
			return 0
		}
		return OverWithPeace
	case others > 0 && !fighting:
		return OverWithoutUs
	case c.now.points(nation).GetOpenTick() > c.old.points(nation).GetOpenTick():
		return OverRefused
	}
	return OverLapsed
}

func compareTreaties(a, b *pb.Treaty) int {
	return cmp.Or(cmp.Compare(a.GetNation(), b.GetNation()), cmp.Compare(a.GetNumber(), b.GetNumber()))
}

// treaties writes about treaties and proposals. A war and an annexation end all of them, and are written themselves.
func (c *chronicle) treaties() {
	broken := c.brokenBy()
	for _, nation := range broken {
		c.note(About{Kind: TreatyBroken, Nation: nation})
	}
	if c.old.treaties == c.now.treaties {
		return
	}
	find := func(p *pages, t *pb.Treaty) *pb.Treaty {
		at, ok := slices.BinarySearchFunc(p.treaties.GetTreaties(), t, compareTreaties)
		if !ok {
			return nil
		}
		return p.treaties.GetTreaties()[at]
	}
	waits := func(p *pages, nation string) bool {
		return slices.ContainsFunc(p.treaties.GetTreaties(), func(t *pb.Treaty) bool {
			return t.GetNation() == nation && !t.GetSigned() && !t.GetProposed()
		})
	}
	var countered, asked []string
	for _, t := range c.old.treaties.GetTreaties() {
		nation, next := t.GetNation(), find(c.now, t)
		if !t.GetSigned() && !t.GetProposed() && !waits(c.now, nation) {
			c.last(true, false, About{Kind: ProposalWaiting, Nation: nation})
			c.last(true, false, About{Kind: ProposalWaiting, Nation: nation, Reason: Counter})
		}
		if next != nil && next.GetSigned() == t.GetSigned() || c.newWar(nation) || c.gone(nation) {
			continue
		}
		about := About{Nation: nation}
		lapsed := c.v.tick >= kernel.Tick(t.GetLapseTick())
		switch {
		case t.GetSigned():
			if about.Kind = TreatyEnded; slices.Contains(broken, nation) {
				continue
			}
		case next != nil:
			about.Kind = TreatySigned
		case !t.GetProposed():
			if about.Kind = ProposalMissed; !lapsed {
				continue
			}
		case slices.ContainsFunc(c.now.treaties.GetTreaties(), func(x *pb.Treaty) bool {
			return x.GetNation() == nation && !x.GetSigned() && !x.GetProposed() && find(c.old, x) == nil
		}):
			countered = append(countered, nation)
			continue
		case lapsed:
			about.Kind = ProposalLapsed
		default:
			about.Kind = c.howItClosed(t)
		}
		if about.Kind == TreatySigned && slices.ContainsFunc(c.acts, func(a orders.Act) bool {
			return a.Kind == orders.KindAnswerProposals && c.v.nationKey(a.Other) == nation && a.Number == t.GetNumber()
		}) {
			continue // The rule has its own entry.
		}
		c.note(about)
	}
	for _, t := range c.now.treaties.GetTreaties() {
		nation := t.GetNation()
		if t.GetSigned() || t.GetProposed() || waits(c.old, nation) || slices.Contains(asked, nation) {
			continue
		}
		asked = append(asked, nation)
		about := About{Kind: ProposalWaiting, Nation: nation}
		if slices.Contains(countered, nation) {
			about.Reason = Counter
		}
		c.last(false, true, about)
	}
}

// howItClosed says what became of a proposal of the nation that is neither open nor in force. One whose terms are all
// carried out with the signature never shows as a treaty, so this looks at what it would have brought.
func (c *chronicle) howItClosed(t *pb.Treaty) EntryKind {
	for _, clause := range t.GetClauses() {
		switch term := clause.GetTerm().GetTerm().(type) {
		case *pb.TreatyTerm_Peace:
			if c.old.atWar(c.own, t.GetNation()) && !c.now.atWar(c.own, t.GetNation()) {
				return TreatySigned
			}
			return ProposalDeclined
		case *pb.TreatyTerm_Technology:
			if term.Technology.GetGiver() == pb.TreatySide_TREATY_SIDE_OTHER {
				if slices.Contains(c.now.technology.GetKnown(), term.Technology.GetTechnology()) {
					return TreatySigned
				}
				return ProposalDeclined
			}
		case *pb.TreatyTerm_Payment:
			if term.Payment.GetAfterHours() > 0 {
				return ProposalDeclined
			}
		default: // It would last, and so would the treaty.
			return ProposalDeclined
		}
	}
	return ProposalClosed // Only gifts and payments at once: the view does not say it.
}

func relationWith(p *pages, nation string) *pb.Relation {
	at, ok := slices.BinarySearchFunc(p.relations, nation, func(r *pb.Relation, key string) int { return cmp.Compare(r.GetNation(), key) })
	if !ok {
		return nil
	}
	return p.relations[at]
}

func pointsFor(list []*pb.CausePoints, cause pb.DiplomaticCause) int32 {
	for _, p := range list {
		if p.GetCause() == cause {
			return p.GetPoints()
		}
	}
	return 0
}

// worse reports whether something has just made the relation with a nation worse.
func (c *chronicle) worse(nation string, cause pb.DiplomaticCause) bool {
	return pointsFor(relationWith(c.now, nation).GetCauses(), cause) < pointsFor(relationWith(c.old, nation).GetCauses(), cause)
}

// broke reports whether the nation of the journal has just broken its word itself.
func (c *chronicle) broke() bool {
	broken := pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_BROKEN
	return pointsFor(relationWith(c.now, c.own).GetReputationCauses(), broken) <
		pointsFor(relationWith(c.old, c.own).GetReputationCauses(), broken)
}

// brokenBy returns who has broken a treaty with the nation. A war or a notice that breaks them is written itself, and so
// is a vassal that breaks away.
func (c *chronicle) brokenBy() []string {
	old, now := c.old.relations, c.now.relations
	if len(old) == 0 || len(now) == 0 || &old[0] == &now[0] || c.broke() {
		return nil
	}
	var list []string
	for _, r := range now {
		nation := r.GetNation()
		if c.worse(nation, pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_BROKEN) && !c.newWar(nation) &&
			(hasNotice(c.old, nation) || !hasNotice(c.now, nation)) &&
			(c.old.overlordOf(nation) != c.own || c.now.overlordOf(nation) != "") {
			list = append(list, nation)
		}
	}
	return list
}

func (p *pages) overlordOf(nation string) string {
	for _, x := range p.vassalages.GetVassals() {
		if x.GetNation() == nation {
			return x.GetOverlord()
		}
	}
	return ""
}

// annexations are public. That of the nation itself is the last thing in its journal, and says where all that it had went.
func (c *chronicle) annexations() {
	if c.old.vassalages == c.now.vassalages {
		return
	}
	for _, x := range c.now.vassalages.GetAnnexed() {
		if slices.ContainsFunc(c.old.vassalages.GetAnnexed(), func(o *pb.AnnexedNation) bool { return o.GetNation() == x.GetNation() }) {
			continue
		}
		switch c.own {
		case x.GetNation():
			c.s.journal.close(c.v.tick)
			c.note(About{Kind: WasAnnexed, Nation: x.GetBy()})
		case x.GetBy():
			c.note(About{Kind: NationAnnexed, Nation: x.GetNation()})
		default:
			c.note(About{Kind: ThirdAnnexed, Nation: x.GetNation(), Enemy: x.GetBy()})
		}
	}
}

func (c *chronicle) vassals() {
	if c.old.vassalages == c.now.vassalages {
		return
	}
	for _, x := range c.old.vassalages.GetVassals() {
		if c.now.overlordOf(x.GetNation()) == x.GetOverlord() || c.annexedNow(x.GetNation()) {
			continue
		}
		switch c.own {
		case x.GetNation():
			reason := Released
			if c.worse(x.GetOverlord(), pb.DiplomaticCause_DIPLOMATIC_CAUSE_CALL_REFUSED) {
				reason = Unprotected
			}
			c.note(About{Kind: OverlordLost, Nation: x.GetOverlord(), Reason: reason})
		case x.GetOverlord():
			reason := Released
			switch {
			case c.worse(x.GetNation(), pb.DiplomaticCause_DIPLOMATIC_CAUSE_CALL_REFUSED):
				reason = Unprotected
			case c.worse(x.GetNation(), pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_BROKEN) && !c.broke():
				reason = BrokeAway
			}
			c.note(About{Kind: VassalLost, Nation: x.GetNation(), Reason: reason})
		}
	}
	for _, x := range c.now.vassalages.GetVassals() {
		if c.old.overlordOf(x.GetNation()) == x.GetOverlord() {
			continue
		}
		switch c.own {
		case x.GetNation():
			c.note(About{Kind: BecameVassal, Nation: x.GetOverlord()})
		case x.GetOverlord():
			c.note(About{Kind: VassalGained, Nation: x.GetNation()})
		}
	}
}

// tally counts own units of which the same is to be told.
type tally struct {
	kind     EntryKind
	province world.ProvinceID
	place    int32
	count    int64
}

// writeUnits writes about the own units that are new, lost or hit, which every nation sees. In a battle there are
// hundreds in one tick, so they are counted first.
func (v *Vision) writeUnits() {
	for i := range v.gone {
		u := &v.gone[i].source
		if v.gone[i].stays || v.disbandedNow(u.ID) {
			continue
		}
		if _, exists := v.world.Unit(u.ID); !exists { // Or another nation has it now.
			v.nations[u.Owner].count(UnitsLost, u)
		}
	}
	for i := range v.state.units {
		u := &v.state.units[i]
		if u.previous < 0 {
			if s := v.nations[u.Owner]; !s.minor {
				s.journal.note(v.tick, About{Kind: UnitsRaised, Thing: u.Type}, 0, 0)
			}
			continue
		}
		if u.Strength >= v.spare.units[u.previous].Strength {
			continue
		}
		if s := v.nations[u.Owner]; u.supply != world.StarvingUnit || v.beside(s, u) {
			s.count(UnitsAttacked, u)
		}
	}
	for id, s := range v.nations {
		if s == nil || len(s.tallies) == 0 {
			continue
		}
		own := v.nationKey(world.NationID(id)) //nolint:gosec // An index.
		if !slices.ContainsFunc(v.vassalages.GetAnnexed(), func(x *pb.AnnexedNation) bool { return x.GetNation() == own }) {
			for _, t := range s.tallies {
				s.journal.write(v.tick, About{Kind: t.kind, Province: v.provinceKey(t.province)}, t.place, t.count, 0)
			}
		}
		s.tallies = s.tallies[:0]
	}
}

func (s *sight) count(kind EntryKind, u *source) {
	if s.minor {
		return
	}
	at := s.provinceAt[u.index]
	for i := range s.tallies { // Few: there is one for each place of a fight.
		if t := &s.tallies[i]; t.kind == kind && t.province == at {
			t.count++
			return
		}
	}
	s.tallies = append(s.tallies, tally{kind, at, u.index + 1, 1})
}

// beside reports whether a nation sees an enemy next to its unit. One that starves loses strength by itself.
func (v *Vision) beside(s *sight, u *source) bool {
	own := v.nationKey(u.Owner)
	for position, serial := range s.serials {
		x := &v.state.units[position]
		if serial != 0 && x.Owner != u.Owner && x.Hex.Distance(u.Hex) <= 1 && s.read.atWar(own, v.nationKey(x.Owner)) {
			return true
		}
	}
	return false
}
