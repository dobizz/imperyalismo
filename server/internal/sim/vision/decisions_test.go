package vision

import (
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/events"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// decision says what players may learn from one field of the world. Exactly one part is set.
type decision struct {
	sentAs   []string // The fields of the view that show it, on visible hexes or as last seen, or to its owner.
	withheld string   // Why no player gets it.
	inside   bool     // The field holds structs whose fields have decisions of their own.
}

func sentAs(fields ...string) decision { return decision{sentAs: fields} }
func withheld(reason string) decision  { return decision{withheld: reason} }
func decidedInside() decision          { return decision{inside: true} }

// empty reports whether nothing is decided, as for a field that is not in the table.
func (d decision) empty() bool { return len(d.sentAs) == 0 && d.withheld == "" && !d.inside }

// roots are the types that hold the state of a match. Add the type of any other state that is kept
// outside the world.
var roots = []reflect.Type{
	reflect.TypeFor[world.World](), reflect.TypeFor[economy.Ledger](), reflect.TypeFor[diplomacy.Relations](),
	reflect.TypeFor[diplomacy.Treaties](), reflect.TypeFor[calendar.Calendar](), reflect.TypeFor[events.Events](),
	reflect.TypeFor[economy.Economy](), reflect.TypeFor[military.Military](), reflect.TypeFor[trade.Market](),
	reflect.TypeFor[tech.Tech](), reflect.TypeFor[espionage.Espionage](), reflect.TypeFor[diplomacy.Wars](),
	reflect.TypeFor[diplomacy.Duties](), reflect.TypeFor[diplomacy.Conferences](),
	reflect.TypeFor[diplomacy.Courts](), reflect.TypeFor[diplomacy.Annals](), reflect.TypeFor[diplomacy.Congress](), reflect.TypeFor[victory.Roll](), reflect.TypeFor[victory.Board](), reflect.TypeFor[victory.Archive](),
	// The kinds of rule are behind an interface, so each is a root of its own.
	reflect.TypeFor[orders.Book](), reflect.TypeFor[orders.TrainWorkers](),
	reflect.TypeFor[orders.Trade](), reflect.TypeFor[orders.Build](),
	reflect.TypeFor[orders.Recruit](), reflect.TypeFor[orders.Stance](), reflect.TypeFor[orders.FallBack](),
	reflect.TypeFor[orders.AnswerProposals](), reflect.TypeFor[orders.AnswerCalls](),
}

// decisions records for every field of the world whether players may get it. A field is hidden until
// view.go or economy.go copies it, whatever this table says, so the table must describe what they do. All of
// package economy that is sent goes only to the nation that it belongs to.
var decisions = map[string]decision{
	"world.World.content":   withheld("the rules of the match. The view names what it shows by key"),
	"world.World.tiles":     decidedInside(),
	"world.World.nations":   decidedInside(),
	"world.World.provinces": decidedInside(),
	"world.World.towns":     decidedInside(),
	"world.World.units":     decidedInside(),
	"world.World.deposits":  decidedInside(),
	"world.World.occupied":  withheld("follows from the provinces"),

	"world.table.rows": decidedInside(),
	"world.table.last": withheld("tells how many were ever created"),

	"world.Tile.Terrain":  sentAs("HexRun.terrain"),
	"world.Tile.Province": sentAs("HexRun.province"),

	"world.Nation.ID":  withheld("internal ID. The view has the key"),
	"world.Nation.Key": sentAs("ViewSnapshot.nation", "HexRun.owner", "HexChange.owner", "HexRun.occupier", "HexChange.occupier", "Unit.owner", "Embassy.nation", "EmbassyDelta.removed", "Siege.besieger", "Contract.nation", "ContractKey.nation", "War.aggressor", "War.defender", "Truce.nation", "Warfare.causes", "Occupation.nation", "Pact.nation", "WarNotice.nation", "CallToWar.nation", "CallToWar.enemy", "Relation.nation", "Treaty.nation", "TreatyEmbargo.nation", "MinorNation.nation", "Vassal.nation", "Vassal.overlord", "AnnexedNation.nation", "AnnexedNation.by", "EliminatedNation.nation", "Resolution.proposer", "Resolution.nation", "Delegate.nation", "DelegateVote.nation", "CongressClaim.nation", "NationBands.nation", "SeasonPlace.nation"),
	// Which nations are minor ones is in the content, and which of them are in a match is known from that too.
	"world.Nation.Minor":   withheld("the content says it"),
	"world.Nation.Fallen":  sentAs("MinorNation.nation"),         // To everybody, see "What an elimination shows" in anti-cheat.md.
	"world.Nation.Capital": sentAs("ProvinceEconomy.connection"), // To its own nation alone, see "Moving the capital" in gameplay.md.

	"world.Province.ID":    withheld("internal ID. The view has the key"),
	"world.Province.Key":   sentAs("HexRun.province", "ProvinceEconomy.province", "EconomyDelta.lost_provinces", "Siege.province", "Occupation.province", "OccupationDelta.removed", "Resolution.province", "CongressClaim.province"),
	"world.Province.Sea":   withheld("the terrain shows it"),
	"world.Province.Owner": sentAs("HexRun.owner", "HexChange.owner"),
	// Only on the hex of the town, to whoever sees it, and remembered like the owner.
	"world.Province.Occupier": sentAs("HexRun.occupier", "HexChange.occupier", "Occupation.occupying"),
	// Only to the owner and the occupier, as the tick of the transfer.
	"world.Province.Since": sentAs("Occupation.transfer_tick"),
	"world.Province.Town":  withheld("internal ID. The view has the hex of the town"),

	"world.Town.ID":       withheld("internal ID"),
	"world.Town.Province": withheld("internal ID. The hex of the town has the province"),
	"world.Town.Hex":      sentAs("Town.column", "Town.row"),

	"world.Unit.ID":    withheld("tells how many units exist. Unit.id is another one, made in ids.go"),
	"world.Unit.Owner": sentAs("Unit.owner"),
	"world.Unit.Type":  sentAs("Unit.type"),
	"world.Unit.Hex":   sentAs("Unit.column", "Unit.row", "UnitMove.column", "UnitMove.row"),
	// Only to the owner: that of a foreign unit tells that its nation is insolvent.
	"world.Unit.Morale": sentAs("Unit.morale", "UnitMove.morale"),
	// Exactly to the owner. Others get how many quarters are left, see "What a fight shows" in anti-cheat.md.
	"world.Unit.Strength": sentAs("Unit.strength", "UnitMove.strength"),
	"world.Unit.Carrier":  sentAs("Unit.aboard", "UnitMove.aboard"), // Only to the owner, as its ID for the ship.
	// Only to the owner: that of a foreign unit tells which technologies its nation has.
	"world.Unit.FullStrength": sentAs("Unit.full_strength", "UnitMove.full_strength"),

	"world.Deposit.ID": withheld("internal ID"),
	// Only of deposits in a province of the nation, and of hidden ones only those that it knows.
	"world.Deposit.Hex":    sentAs("ProvinceDeposit.column", "ProvinceDeposit.row"),
	"world.Deposit.Good":   sentAs("BuildingChoice.goods", "ProvinceDeposit.good"),
	"world.Deposit.Hidden": sentAs("ProvinceDeposit.underground"),

	"economy.Ledger.assets":   withheld("the content has the goods"),
	"economy.Ledger.accounts": decidedInside(),
	"economy.Ledger.flows":    withheld("the totals of all nations"),

	"economy.Ledger.open":     withheld("each nation gets its part once the minute is over"),
	"economy.Ledger.closed":   decidedInside(),
	"economy.Ledger.revision": withheld("tells how much all nations trade"),

	"economy.row.account":  withheld("internal ID. Each nation gets only its own account"),
	"economy.row.balances": sentAs("Finances.money", "Stock.good", "Stock.amount"),

	"economy.posting.nation": withheld("internal ID. Each nation gets only its own flows"),
	"economy.posting.column": sentAs("Flow.good"),
	"economy.posting.reason": sentAs("Flow.reason"),
	"economy.posting.gained": sentAs("Flow.gained"),
	"economy.posting.lost":   sentAs("Flow.lost"),

	"economy.Economy.rules":     withheld("the rules, which are in the content, and the map"),
	"economy.Economy.provinces": decidedInside(),

	"economy.Economy.nations":      decidedInside(),
	"economy.Economy.writtenOff":   withheld("tells that somebody went bankrupt"),
	"economy.Economy.ticksPerYear": withheld("the pace of the match, which the lobby shows"),
	"economy.Economy.lastEscrow":   withheld("tells how much all nations have built"),

	"economy.Economy.revision": withheld("tells how much all nations do"),
	"economy.Economy.network":  sentAs("ProvinceEconomy.connection", "ProvinceEconomy.load_distance"),

	"economy.nation.gone":   withheld("the list of nations that have lost says it"),
	"economy.nation.id":     withheld("internal ID"),
	"economy.nation.rules":  withheld("the rules with what the technologies of the nation change. The numbers of its economy show it"),
	"economy.nation.debt":   sentAs("Finances.debt", "Finances.stage"),
	"economy.nation.earned": withheld("the income shows it after the next hour"),
	"economy.nation.taxed":  withheld("the flows of the nation show its taxes. An overlord gets only the tribute"),
	"economy.nation.income": sentAs("Finances.income"),
	"economy.nation.limit":  sentAs("Finances.credit_limit"),
	// The lender of a loan is also told that the borrower is insolvent.
	"economy.nation.insolventSince": sentAs("Finances.bankrupt_tick", "Contract.debtor_insolvent"),
	"economy.nation.foodBefore":     withheld("only for the rules"),
	"economy.nation.bankrupt":       sentAs("Finances.stage"),
	"economy.nation.transport":      sentAs("Transport.land_used", "Transport.land", "Transport.sea_used", "Transport.sea"),

	"economy.province.buildings":     decidedInside(),
	"economy.province.unrest":        sentAs("ProvinceEconomy.unrest", "ProvinceEconomy.unrest_per_hour"),
	"economy.province.acquired":      sentAs("ProvinceEconomy.load_new", "Governance.load"),
	"economy.province.laborers":      sentAs("ProvinceEconomy.laborers", "ProvinceEconomy.labour"),
	"economy.province.artisans":      sentAs("ProvinceEconomy.artisans", "ProvinceEconomy.labour"),
	"economy.province.masters":       sentAs("ProvinceEconomy.masters", "ProvinceEconomy.labour"),
	"economy.province.unfed":         sentAs("ProvinceEconomy.unfed", "ProvinceEconomy.labour_lost_to_hunger"),
	"economy.province.wanting":       sentAs("ProvinceEconomy.wanting", "ProvinceEconomy.labour_lost_to_wants"),
	"economy.province.hunger":        sentAs("ProvinceEconomy.hunger"),
	"economy.province.ruledArtisans": withheld("which workers a rule asked for. It shows only in why they wait, see Training.wait"),
	"economy.province.ruledMasters":  withheld("the same"),
	"economy.Economy.reserve":        withheld("how the reserves of the standing orders are asked"),
	// The reserves and rules of a nation go to that nation alone.
	"orders.Book.assets":   withheld("from the content"),
	"orders.Book.most":     withheld("from the content"),
	"orders.Book.pause":    withheld("from the content"),
	"orders.Book.nations":  decidedInside(),
	"orders.Book.acts":     withheld("empty after each tick. The journal of the nation has its own"),
	"orders.Book.revision": withheld("only tells vision to look again"),
	"orders.list.nation":   withheld("internal ID. The view is that of the nation"),
	"orders.list.reserves": decidedInside(),
	"orders.list.rules":    decidedInside(),
	"orders.list.last":     withheld("tells how many rules there were, which the numbers of the rules hint at anyway"),
	"orders.Entry.Number":  sentAs("StandingRule.rule"),
	"orders.Entry.On":      sentAs("StandingRule.on"),
	// The fields of a rule have their decisions below.
	"orders.Entry.Rule":       sentAs("TrainWorkersRule.province", "TrainWorkersRule.level", "TrainWorkersRule.count"),
	"orders.Entry.Outcome":    sentAs("StandingRule.outcome"),
	"orders.Entry.Since":      sentAs("StandingRule.since_tick"),
	"orders.Entry.Offer":      sentAs("StandingRule.offer"), // Encrypted, as in OwnOffer.id.
	"orders.Trade.Buy":        withheld("the kind of the rule says it"),
	"orders.Trade.Good":       sentAs("TradeRule.good"),
	"orders.Trade.Quantity":   sentAs("TradeRule.quantity"),
	"orders.Trade.Price":      sentAs("TradeRule.price"),
	"orders.Trade.Stock":      sentAs("TradeRule.stock"),
	"orders.Build.Province":   sentAs("BuildRule.province"),
	"orders.Build.Steps":      decidedInside(),
	"orders.Step.Building":    sentAs("BuildStep.building"),
	"orders.Step.Good":        sentAs("BuildStep.good"),
	"orders.Step.Count":       sentAs("BuildStep.count"),
	"orders.Recruit.Province": sentAs("RecruitRule.province", "RecruitRule.borders"),
	"orders.Recruit.Unit":     sentAs("RecruitRule.unit"),
	"orders.Recruit.Count":    sentAs("RecruitRule.count"),
	"orders.Stance.Scope":     decidedInside(),
	"orders.Stance.Stance":    sentAs("StanceRule.stance"),
	"orders.FallBack.Scope":   decidedInside(),
	"orders.FallBack.Percent": sentAs("FallBackRule.strength_percent"),
	"orders.Scope.Branch":     sentAs("UnitScope.branch"),
	"orders.Scope.Province":   sentAs("UnitScope.province"),
	// Only to the nation itself: it tells whom it trusts, and how to get a treaty or a war from it.
	"orders.AnswerProposals.Attitude": decidedInside(),
	"orders.AnswerProposals.Terms":    sentAs("AnswerProposalsRule.terms"),
	"orders.AnswerCalls.Attitude":     decidedInside(),
	"orders.AnswerCalls.Attacked":     sentAs("AnswerCallsRule.attacked"),
	"orders.Attitude.Reply":           sentAs("AnswerProposalsRule.answer", "AnswerCallsRule.answer"),
	"orders.Attitude.From":            sentAs("AnswerProposalsRule.nation", "AnswerCallsRule.nation"),
	"orders.Attitude.Relation":        sentAs("AnswerProposalsRule.relation", "AnswerCallsRule.relation"),
	"orders.TrainWorkers.Province":    sentAs("TrainWorkersRule.province"),
	"orders.TrainWorkers.Level":       sentAs("TrainWorkersRule.level"),
	"orders.TrainWorkers.Count":       sentAs("TrainWorkersRule.count"),
	"economy.Amount.Asset":            sentAs("Stock.good"),
	"economy.Amount.Amount":           sentAs("Stock.amount"),
	"economy.province.newArtisans":    sentAs("Training.workers", "Training.wait"),
	"economy.province.newMasters":     sentAs("Training.workers", "Training.wait"),
	"economy.province.queue":          decidedInside(),
	"economy.province.blockaded":      sentAs("ProvinceEconomy.connection"),
	"economy.province.lastWork":       withheld("tells how much was ever ordered in the province"),
	"economy.province.builder":        withheld("internal ID. The orders are shown only to the nation that gave them"),

	"economy.province.runs":   decidedInside(),
	"economy.province.worker": withheld("internal ID. What the buildings did is shown only to the nation they worked for"),

	"economy.building.kind":    sentAs("Building.building", "Construction.building", "ProvinceEconomy.free_slots"),
	"economy.building.option":  sentAs("Building.good", "Construction.good"),
	"economy.building.deposit": sentAs("ProvinceDeposit.used"), // And it leaves can_build. The ID is not sent.

	"economy.province.survey":     decidedInside(),
	"economy.province.surveyedBy": sentAs("Survey.finished"),
	"economy.survey.ordered":      sentAs("Survey.wait"), // And what is missing.
	"economy.survey.done":         sentAs("Survey.done"),
	"economy.survey.escrow":       sentAs("Survey.wait"),

	// To the nation alone, in the province that the capital moves to.
	"economy.nation.move":       decidedInside(),
	"economy.relocation.to":     sentAs("ProvinceEconomy.province"), // Which has the move.
	"economy.relocation.done":   sentAs("CapitalMove.done"),
	"economy.relocation.escrow": sentAs("CapitalMove.wait"),

	// Only to the owner, who is not told who did it, or how long it lasts.
	"economy.province.broken": decidedInside(),
	"economy.broken.at":       sentAs("Building.limit"),
	"economy.broken.last":     withheld("the owner sees when the building works again"),

	"economy.work.building": decidedInside(),
	"economy.work.id":       sentAs("Construction.id"),
	"economy.work.done":     sentAs("Construction.done"),
	"economy.work.escrow":   sentAs("Construction.paid", "Construction.wait"),
	"economy.work.ruled":    withheld("whether a rule asked for it. It shows only in why it waits, see Construction.wait"),

	"economy.run.option": withheld("what the building made shows it"),
	"economy.run.level":  sentAs("Building.share", "ProvinceEconomy.labour_used"),
	"economy.run.limit":  sentAs("Building.limit"),
	"economy.run.input":  sentAs("Building.lacking"),

	"military.Military.rules":      withheld("the rules, which are in the content, and the map"),
	"military.Military.nations":    withheld("the rules with what the technologies of the nation change"),
	"military.Military.provinces":  decidedInside(),
	"military.Military.lastEscrow": withheld("tells how much all nations have recruited"),

	"military.Military.marches":   decidedInside(),
	"military.Military.lastAsked": withheld("tells how many orders all nations have given"),
	"military.Military.shortages": decidedInside(),
	// All of a siege goes only to the holder of its town and to the besieger, see "What a siege shows" in
	// anti-cheat.md.
	"military.Military.sieges": decidedInside(),
	"military.siege.province":  sentAs("Siege.province"),
	"military.siege.besieger":  sentAs("Siege.besieger"),
	"military.siege.progress":  sentAs("Siege.progress"),
	"military.siege.needed":    sentAs("Siege.needed"),
	"military.siege.pace":      sentAs("Siege.pace"),
	// Only to the owner of a port and to the blockader, see "What a blockade and a raid show" in anti-cheat.md.
	"military.Military.blockades": decidedInside(),
	"military.blockade.province":  sentAs("Blockade.province"),
	"military.blockade.blockader": sentAs("Blockade.blockader"),
	"military.blockade.held":      withheld("neither is told of one that has not held long enough. The fleet itself can be seen"),
	"military.Military.areas":     decidedInside(),
	"military.Military.revision":  withheld("only tells vision to look again"),
	// Only to the nation itself. It follows from what the nation has and knows.
	"military.supplyArea.reached":    sentAs("SupplyReach.land", "SupplyReach.sea"),
	"military.supplyArea.sources":    withheld("only saves work. The nation knows its provinces and ports"),
	"military.supplyArea.unexplored": withheld("only saves work"),
	"military.shortage.unit":         withheld("internal ID. The view has the unit"),
	"military.shortage.ticks":        sentAs("Unit.supply", "UnitMove.supply"),           // Only as a stage, to the owner.
	"military.shortage.dry":          sentAs("Unit.lacks_goods", "UnitMove.lacks_goods"), // Only to the owner.
	"military.Military.ready":        withheld("only for the rules"),
	"military.Military.chance":       withheld("whoever knows it knows the luck of every strike"),
	"military.Military.finder":       withheld("working memory of path searches"),

	"military.march.unit":  withheld("internal ID. The view has the unit"),
	"military.march.owner": withheld("internal ID"),
	"military.march.goal":  sentAs("UnitRoute.hexes"),
	"military.march.asked": withheld("tells how many orders all nations have given"),
	"military.march.route": sentAs("UnitStep.column", "UnitStep.row"),
	"military.march.from":  sentAs("UnitStep.from_tick"),
	"military.march.to":    sentAs("UnitStep.to_tick"),
	// All of these only to the owner of the unit, and none of them for a foreign one.
	"military.march.stance": sentAs("Unit.stance", "UnitMove.stance"),
	"military.march.kind":   sentAs("UnitOrder.kind"),
	"military.march.pace":   withheld("the ticks of the step show it"),
	"military.march.post":   sentAs("UnitOrder.hexes"), // Not of a patrol that has left its way.
	"military.march.away":   withheld("the route shows it"),
	// Only that of an order to attack, as the ID that the player has for the unit.
	"military.march.enemy":      sentAs("UnitOrder.target"),
	"military.march.enemyOwner": withheld("internal ID. The view has the unit"),
	"military.march.seen":       withheld("the view shows where the enemy is, and the way of the unit leads there"),
	"military.march.aim":        withheld("only for the rules"),
	"military.march.points":     sentAs("UnitOrder.hexes"),
	"military.march.leg":        withheld("the route shows it"),
	"military.march.back":       withheld("the route shows it"),
	"military.march.ward":       sentAs("UnitOrder.target"),
	// Only to the owner, like the rest.
	"military.march.routed":    sentAs("Unit.routed", "UnitMove.routed"),
	"military.march.sheltered": withheld("the route shows it"),
	"military.march.dash":      withheld("the route shows it"),
	"military.march.haven":     withheld("the route shows where the unit goes"),
	"military.march.due":       withheld("only for the rules"),
	"military.march.unrest":    withheld("only for the rules. The morale of the unit shows that it was hit"),

	"military.province.queue":     decidedInside(),
	"military.province.last":      withheld("tells how much was ever ordered in the province"),
	"military.province.recruiter": withheld("internal ID"),
	// Only to the owner of the province, if it gave the orders.
	"military.recruits.kind":   sentAs("Recruitment.unit"),
	"military.recruits.id":     sentAs("Recruitment.id"),
	"military.recruits.done":   sentAs("Recruitment.done"),
	"military.recruits.escrow": sentAs("Recruitment.paid"),
	"military.recruits.ruled":  withheld("the nation sees its rules, and what a unit waits for says it"),
	"military.recruits.price":  withheld("the nation knows what it paid"),
	"military.recruits.time":   sentAs("Recruitment.needed"),

	"trade.Market.rules":        withheld("the rules, which are in the content, and the map"),
	"trade.Market.nations":      withheld("internal IDs"),
	"trade.Market.minor":        withheld("the content says it, and the list of minor nations for one that has fallen"),
	"trade.Market.offers":       decidedInside(),
	"trade.Market.lastOffer":    withheld("tells how much all nations offer"),
	"trade.Market.issued":       withheld("only for the rules"),
	"trade.Market.policies":     decidedInside(),
	"trade.Market.shipments":    decidedInside(),
	"trade.Market.lastShipment": withheld("tells how much all nations trade"),
	"trade.Market.prices":       decidedInside(),
	"trade.Market.raids":        decidedInside(),
	"trade.Market.revision":     withheld("tells how much all nations trade"),
	"trade.Market.deals":        withheld("empty after each tick. The journal of each side has its own"),
	"trade.Market.sales":        withheld("tells who trades with whom. Only operators may know"),
	"trade.Market.ways":         withheld("working memory. The arrival tick says how long the way is"),

	// Only offers that the nation may take part in, and its own.
	"trade.offer.id":      withheld("tells how many offers were ever made. Offer.id is another one, made in ids.go"),
	"trade.offer.nation":  sentAs("Offer.nation"),
	"trade.offer.side":    sentAs("Offer.side", "OwnOffer.side"),
	"trade.offer.good":    sentAs("Offer.good", "OwnOffer.good"),
	"trade.offer.units":   sentAs("Offer.quantity", "OwnOffer.quantity"),
	"trade.offer.price":   sentAs("Offer.price", "OwnOffer.price"),
	"trade.offer.period":  withheld("no design says who may know how old an offer is"),
	"trade.offer.serials": sentAs("Offer.id", "OwnOffer.id", "MarketDelta.removed_offers"), // Encrypted, and only that of the nation.
	// Only of the nation's own offers. The partners do not learn who else may take part.
	"trade.offer.partners": sentAs("OwnOffer.partners"),

	// Only what the nation decided about others, and what others decided about it.
	"trade.policy.set":     withheld("the percentage is enough"),
	"trade.policy.tariff":  sentAs("TradePartner.tariff", "TradePartner.tariff_abroad"),
	"trade.policy.closed":  sentAs("TradePartner.embargo", "TradePartner.embargo_abroad"),
	"trade.policy.changed": sentAs("TradePartner.embargo_change_tick"), // Only of the nation's own.

	// Only to the buyer, who knows what it has bought.
	"trade.shipment.id":       withheld("tells how much all nations trade"),
	"trade.shipment.seller":   sentAs("Cargo.partner"),
	"trade.shipment.buyer":    withheld("internal ID. Each nation gets only its own cargo"),
	"trade.shipment.good":     sentAs("Cargo.good"),
	"trade.shipment.units":    sentAs("Cargo.amount"),
	"trade.shipment.from":     withheld("nobody is told where cargo is, not even its owner or who raids it"),
	"trade.shipment.to":       withheld("the same"),
	"trade.shipment.departed": withheld("the same"),
	"trade.shipment.due":      sentAs("Cargo.arrival_tick"),

	// Each only to the nation that it was told to.
	"trade.Raid.Number":   sentAs("Raid.number", "MarketDelta.removed_raids"),
	"trade.Raid.Tick":     sentAs("Raid.tick"),
	"trade.Raid.Good":     sentAs("Raid.good"),
	"trade.Raid.Quantity": sentAs("Raid.amount"),
	"trade.Raid.Lost":     sentAs("Raid.lost"),
	"trade.Raid.Raider":   sentAs("Raid.raider"), // 0 if the nation did not see it.

	// Public, because only trades between offers that are open to everyone count.
	"trade.record.good":  sentAs("MarketPrice.good"),
	"trade.record.hour":  sentAs("MarketPrice.hour_tick"),
	"trade.record.units": sentAs("MarketPrice.quantity", "MarketPrice.price"),
	"trade.record.value": sentAs("MarketPrice.price"),

	"diplomacy.Relations.relation":   withheld("the rules, which are in the content"),
	"diplomacy.Relations.reputation": withheld("the rules, which are in the content"),
	"diplomacy.Relations.nations":    withheld("internal IDs"),
	"diplomacy.Relations.pairs":      decidedInside(), // Each only to the two nations of the pair. Nobody is told that of two others.
	"diplomacy.Relations.trust":      decidedInside(), // Public by design.
	"diplomacy.entry.cause":          sentAs("CausePoints.cause"),
	"diplomacy.entry.points":         sentAs("CausePoints.points", "Relation.relation", "Relation.reputation"),
	"diplomacy.Relations.revision":   withheld("tells how often the relations of all nations change"),

	"diplomacy.Treaties.rules": withheld("the rules, which are in the content"),
	"diplomacy.Treaties.last":  withheld("tells how much all nations negotiate"),
	// Only to the two nations of each treaty, see "What relations and treaties show" in anti-cheat.md.
	"diplomacy.Treaties.list":    decidedInside(),
	"diplomacy.Treaty.id":        withheld("tells how much all nations negotiate. The view has the number of the pair"),
	"diplomacy.Treaty.Number":    sentAs("Treaty.number"),
	"diplomacy.Treaty.Proposer":  sentAs("Treaty.proposed", "TreatyPayment.payer", "TreatyTechnology.giver", "TreatySubsidy.payer", "TreatyLoan.lender", "TreatyEmbargo.sender", "TreatyEmbargo.other", "TreatyVassalage.vassal", "TreatyAnnexation.vassal"),
	"diplomacy.Treaty.Recipient": sentAs("Treaty.proposed"),
	"diplomacy.Treaty.Signed":    sentAs("Treaty.signed", "Treaty.breakable"),
	"diplomacy.Treaty.Since":     sentAs("Treaty.lapse_tick", "TreatyClause.due_tick"),
	"diplomacy.Treaty.Clauses":   decidedInside(),
	"diplomacy.Clause.Done":      sentAs("TreatyClause.done"),
	// All of each term. Both nations have agreed to it, or one has proposed it to the other.
	"diplomacy.Clause.Term": sentAs(
		"TreatyPayment.money", "GoodAmount.good", "GoodAmount.amount", "TreatyPayment.after_hours",
		"TreatyTechnology.technology", "TreatyEmbassy.hours", "TreatyTradeAgreement.hours", "TreatyEmbargo.hours",
		"TreatySubsidy.money", "TreatySubsidy.every_hours", "TreatySubsidy.times",
		"TreatyLoan.amount", "TreatyLoan.repayment", "TreatyLoan.every_hours", "TreatyLoan.instalments",
		"TreatyNonAggressionPact.hours", "TreatyDefensivePact.hours", "TreatyAlliance.hours",
		"TreatyVassalage.tribute_percent",
	),
	"diplomacy.Treaties.drafts":  withheld("tells how much all nations negotiate"),
	"diplomacy.Treaties.numbers": withheld("tells how much two nations negotiate. Each treaty has its own number"),

	"diplomacy.Treaties.revision": withheld("tells how much all nations negotiate"),
	"diplomacy.Treaties.bank":     withheld("how the parts are connected"),
	"diplomacy.Treaties.trusted":  withheld("no design says who may know when a nation last earned trust"),
	// Only to the two nations of each subsidy and loan, see "What a loan or subsidy shows" in anti-cheat.md.
	"diplomacy.Treaties.contracts": decidedInside(),
	"diplomacy.contract.treaty":    withheld("tells how much all nations negotiate. The view has the number of the pair"),
	"diplomacy.contract.clause":    sentAs("Contract.number", "ContractKey.number", "Contract.term", "ContractKey.term", "Contract.loan", "Contract.pays", "Contract.good"),
	"diplomacy.contract.paid":      sentAs("Contract.left", "Contract.instalments"),
	"diplomacy.contract.start":     sentAs("Contract.due_tick"),
	"diplomacy.contract.called":    sentAs("Contract.due_tick"),
	"diplomacy.contract.late":      sentAs("Contract.late_since_tick"),
	"diplomacy.contract.defaulted": sentAs("Contract.defaulted"),
	"diplomacy.contract.trustless": withheld("only for the rules"),
	// Only to the two nations of an embassy, each of which gets the figures of the other.
	"diplomacy.Treaties.reports":   decidedInside(),
	"diplomacy.embassyReport.low":  withheld("internal ID. The view has the key of the host"),
	"diplomacy.embassyReport.high": withheld("internal ID. The same"),
	"diplomacy.embassyReport.tick": sentAs("Embassy.tick"),
	// Rounded to one significant digit, see "What an embassy shows" in anti-cheat.md.
	"diplomacy.embassyReport.figures": decidedInside(),
	"diplomacy.Figures.Provinces":     sentAs("Embassy.provinces"),
	"diplomacy.Figures.Population":    sentAs("Embassy.population"),
	"diplomacy.Figures.Money":         sentAs("Embassy.money"),
	"diplomacy.Figures.Income":        sentAs("Embassy.income"),
	"diplomacy.Figures.Soldiers":      sentAs("Embassy.soldiers"),
	"diplomacy.Figures.Warships":      sentAs("Embassy.warships"),

	"diplomacy.Treaties.wars":  withheld("how the parts are connected"),
	"diplomacy.Treaties.realm": withheld("the same"),

	// Only to the two nations of each pact, and what is left of a broken one only to the nation that broke it.
	"diplomacy.Treaties.pacts":  decidedInside(),
	"diplomacy.pactTable.bound": sentAs("Pact.kind", "Pact.notice_ticks"),
	// To everybody, see "What a vassalage shows" in anti-cheat.md. The tribute is only in the treaty.
	"diplomacy.pactTable.overlord": sentAs("Vassal.overlord"),
	"diplomacy.pactTable.since":    sentAs("Vassal.since_tick", "Vassal.annexable_tick"),
	"diplomacy.pactTable.vassals":  withheld("follows from the overlords"),
	// To everybody, but how a nation lost only to itself when it is over, see "What an elimination shows".
	"victory.Roll.falls":     decidedInside(),
	"victory.Roll.resigning": withheld("nobody learns that a nation resigned"),
	"victory.Roll.end":       withheld("the match itself tells its players"),
	"victory.Roll.winner":    withheld("the match itself tells its players"),
	"victory.Fall.Nation":    sentAs("EliminatedNation.nation"),
	"victory.Fall.Route":     withheld("a bankruptcy and a resignation are secret"),
	"victory.Fall.Tick":      sentAs("EliminatedNation.tick"),
	// To everybody, hours late and in bands, see "What the scores show". It holds no exact score.
	"victory.Board.rules":     withheld("the rules, which are in the content"),
	"victory.Board.samples":   decidedInside(),
	"victory.Sample.Tick":     sentAs("Scoreboard.tick"),
	"victory.Sample.Nations":  decidedInside(),
	"victory.Bands.Nation":    withheld("internal ID. The view has the key"),
	"victory.Bands.Economy":   sentAs("NationBands.economy"),
	"victory.Bands.Diplomacy": sentAs("NationBands.diplomacy"),
	"victory.Bands.Military":  sentAs("NationBands.military"),
	// To everybody, and as late as the bands. The board hands out no season before.
	"victory.Board.seasons": decidedInside(),
	"victory.Season.Tick":   sentAs("Season.tick"),
	"victory.Season.Number": sentAs("Season.number"),
	"victory.Season.Order":  sentAs("SeasonPlace.place"),
	// Nobody gets any of it from here. The results tell it once the match is over, see "What the results show".
	"victory.Archive.days":         decidedInside(),
	"victory.Archive.adopted":      decidedInside(),
	"victory.Totals.Tick":          withheld("secret until the match is over"),
	"victory.Totals.Nations":       decidedInside(),
	"victory.Total.Nation":         withheld("secret until the match is over"),
	"victory.Total.Points":         withheld("an exact score is secret until the match is over"),
	"victory.Adoption.Tick":        withheld("only for the results. The Congress shows the last one"),
	"victory.Adoption.Resolution":  decidedInside(),
	"diplomacy.Annals.list":        decidedInside(),
	"diplomacy.Annexed.Nation":     sentAs("AnnexedNation.nation"),
	"diplomacy.Annexed.By":         sentAs("AnnexedNation.by"),
	"diplomacy.Annexed.Tick":       sentAs("AnnexedNation.tick"),
	"diplomacy.Annexed.Since":      sentAs("AnnexedNation.vassal_since_tick"),
	"diplomacy.pactTable.any":      withheld("tells of the alliances of others"),
	"diplomacy.pactTable.revision": withheld("only tells when to work the table out again"),
	"diplomacy.pactTable.read":     withheld("the same"),
	"diplomacy.Treaties.partings":  decidedInside(),
	"diplomacy.parting.breaker":    withheld("internal ID. The view goes to that nation"),
	"diplomacy.parting.other":      withheld("internal ID. The view has the key"),
	"diplomacy.parting.until":      sentAs("Pact.until_tick"),

	"diplomacy.Duties.answer":   withheld("the rules, which are in the content"),
	"diplomacy.Duties.revision": withheld("tells of the notices and calls of others"),
	// Only to the two nations of each notice.
	"diplomacy.Duties.notices":  decidedInside(),
	"diplomacy.Notice.Nation":   sentAs("WarNotice.given"),
	"diplomacy.Notice.Other":    sentAs("WarNotice.given"),
	"diplomacy.Notice.Start":    sentAs("WarNotice.start_tick"),
	"diplomacy.Notice.Declared": withheld("the other nation could tell whether an ally has called"),
	"diplomacy.Notice.callers":  withheld("the other nation could tell which ally has called"),
	// Only to the caller and the called nation.
	"diplomacy.Duties.calls": decidedInside(),
	"diplomacy.Call.Caller":  sentAs("CallToWar.received"),
	"diplomacy.Call.Called":  sentAs("CallToWar.received"),
	"diplomacy.Call.Enemy":   withheld("internal ID. The view has the key"),
	"diplomacy.Call.Until":   sentAs("CallToWar.until_tick"),
	// Only to the called nation: it tells the caller of a pact with the enemy.
	"diplomacy.Call.Binding": sentAs("CallToWar.binding"),

	"diplomacy.Wars.truceTicks": withheld("the rules, which are in the content"),
	"diplomacy.Wars.memory":     withheld("the rules, which are in the content"),
	"diplomacy.Wars.transfer":   withheld("the rules, which are in the content"),
	"diplomacy.Wars.unrest":     withheld("the rules, which are in the content"),
	"diplomacy.Wars.revision":   withheld("only tells vision to look again"),
	"diplomacy.Wars.foes":       withheld("follows from the wars"),
	"diplomacy.Wars.earned":     withheld("only counts in the score, of which players see a band"),
	// Wars are public.
	"diplomacy.Wars.wars":     decidedInside(),
	"diplomacy.War.Aggressor": sentAs("War.aggressor"),
	"diplomacy.War.Defender":  sentAs("War.defender"),
	"diplomacy.War.Since":     sentAs("War.since_tick"),
	"diplomacy.War.Caused":    sentAs("War.with_cause"),
	// Only to the two nations of each truce.
	"diplomacy.Wars.truces": decidedInside(),
	"diplomacy.truce.low":   sentAs("Truce.nation"),
	"diplomacy.truce.high":  sentAs("Truce.nation"),
	"diplomacy.truce.until": sentAs("Truce.until_tick"),
	// What gives a nation a cause is all about itself. Only that nation is told that it has one, by name of the
	// other, and only from what it knows, see "What war shows" in anti-cheat.md.
	"diplomacy.Wars.homelands": withheld("in the content"),
	"diplomacy.Wars.wrongs":    decidedInside(),
	"diplomacy.wrong.victim":   withheld("internal ID. The view goes to that nation"),
	"diplomacy.wrong.offender": sentAs("Warfare.causes"),
	"diplomacy.wrong.tick":     withheld("only whether the cause still holds is told"),
	"diplomacy.Wars.claims":    decidedInside(),
	"diplomacy.claim.claimant": withheld("internal ID. The view goes to that nation"),
	"diplomacy.claim.province": withheld("only whether there is a cause is told"),
	"diplomacy.claim.holder":   sentAs("Warfare.causes"),

	// Only to the two sides of each war, see "What war points show" in anti-cheat.md.
	"diplomacy.Wars.points":           decidedInside(),
	"diplomacy.pointRules.most":       withheld("the rules, which are in the content"),
	"diplomacy.pointRules.unitDucats": withheld("the same"),
	"diplomacy.pointRules.unitMost":   withheld("the same"),
	"diplomacy.pointRules.town":       withheld("the same"),
	"diplomacy.pointRules.capital":    withheld("the same"),
	"diplomacy.Wars.scores":           decidedInside(),
	"diplomacy.score.nation":          withheld("internal ID. The view goes to both nations of the war"),
	"diplomacy.score.enemy":           sentAs("WarPoints.nation"),
	"diplomacy.score.points":          sentAs("WarPoints.own", "WarPoints.other"),
	"diplomacy.Wars.prizes":           decidedInside(),
	"diplomacy.prize.nation":          withheld("internal ID. The view goes to both nations of the war"),
	"diplomacy.prize.enemy":           sentAs("WarPoints.nation"),
	"diplomacy.prize.province":        withheld("only the sum is told"),
	"diplomacy.prize.points":          sentAs("WarPoints.own", "WarPoints.other"),
	"diplomacy.prize.won":             withheld("only for the rules"),
	// Both are empty after each tick. Vision tells the owner of the unit, and nobody else.
	"military.Military.struck": decidedInside(),
	"military.Strike.Unit":     sentAs("Strike.unit"),   // Only by the own ID of its owner.
	"military.Strike.Target":   sentAs("Strike.target"), // Only if the owner of the other unit sees it afterwards.
	"military.Military.ended":  decidedInside(),
	"military.Ended.Unit":      sentAs("LostUnit.unit"),
	"military.Ended.Why":       sentAs("LostUnit.reason"),
	"military.Military.felled": withheld("empty after each tick. What counts of it is in the points"),

	// Only to a nation about itself, and only for minor nations whose land it has seen, see "What minor nations tell" in
	// docs/design/anti-cheat.md.
	"diplomacy.Courts.rules":    withheld("the rules, which are in the content"),
	"diplomacy.Courts.players":  withheld("internal IDs"),
	"diplomacy.Courts.list":     decidedInside(),
	"diplomacy.Courts.revision": withheld("only tells vision to look again"),
	"diplomacy.court.minor":     sentAs("MinorNation.nation"),
	"diplomacy.court.lands":     withheld("only for the rules, from the content or the fall of the nation"),
	"diplomacy.court.fallen":    withheld("the list of nations that have lost says it"),
	"diplomacy.court.fate":      sentAs("MinorNation.fate"),
	"diplomacy.court.heir":      sentAs("MinorNation.fate"), // Only whether it is the viewer.
	"diplomacy.court.met":       withheld("a nation gets only the minor ones that it knows, and not who else does"),
	"diplomacy.court.suitors":   sentAs("MinorNation.courted"),
	"diplomacy.court.suits":     decidedInside(),
	"diplomacy.suit.favour":     sentAs("MinorNation.favour", "MinorNation.rank"),
	"diplomacy.suit.change":     sentAs("MinorNation.change"),
	"diplomacy.suit.last":       withheld("only for the change"),
	"diplomacy.suit.subsidy":    sentAs("MinorNation.subsidy"),
	"diplomacy.suit.unpaid":     sentAs("MinorNation.unpaid"),
	"diplomacy.suit.traded":     withheld("only for the rules. The nation knows its trade"),
	"diplomacy.suit.conquered":  withheld("only for the rules"),

	// Only to the nation that a conference is on, and to those at war with it, see "What a peace conference shows" in
	// anti-cheat.md.
	"diplomacy.Conferences.war":       sentAs("WarPoints.open_tick"),
	"diplomacy.Conferences.length":    withheld("the rules, which are in the content"),
	"diplomacy.Conferences.pause":     withheld("the same"),
	"diplomacy.Conferences.least":     withheld("the same"),
	"diplomacy.Conferences.provinces": withheld("the same"),
	"diplomacy.Conferences.province":  sentAs("ProvinceDemand.cost"),
	"diplomacy.Conferences.capital":   sentAs("ProvinceDemand.cost"),
	"diplomacy.Conferences.share":     sentAs("ProvinceDemand.cost"),
	"diplomacy.Conferences.ducats":    sentAs("ConferenceParty.money_cost"),
	"diplomacy.Conferences.revision":  withheld("only tells vision to look again"),
	"diplomacy.Conferences.list":      decidedInside(),
	"diplomacy.conference.enemy":      sentAs("PeaceConference.nation"),
	"diplomacy.conference.end":        sentAs("PeaceConference.end_tick"),
	// Only to the enemy: it also changes with what only the enemy knows.
	"diplomacy.conference.changed": sentAs("PeaceConference.revision"),
	"diplomacy.conference.parties": decidedInside(),
	"diplomacy.party.nation":       sentAs("ConferenceParty.nation"),
	"diplomacy.party.demands":      decidedInside(),
	"diplomacy.Demands.Provinces":  sentAs("ProvinceDemand.province"),
	"diplomacy.Demands.Money":      sentAs("ConferenceParty.money"),
	// The first two only to the enemy, and the third to all others.
	"diplomacy.party.agreed":         sentAs("ProvinceDemand.granted", "ConferenceParty.money_granted"),
	"diplomacy.party.silent":         sentAs("ProvinceDemand.granted_by_silence"),
	"diplomacy.party.shown":          sentAs("ProvinceDemand.granted", "ConferenceParty.money_granted"),
	"diplomacy.Conferences.refusals": decidedInside(),
	"diplomacy.refusal.enemy":        withheld("internal ID. The view has the key"),
	"diplomacy.refusal.until":        sentAs("WarPoints.open_tick"),

	"diplomacy.Conferences.recognised": withheld("how the parts are connected"),
	"diplomacy.Conferences.claim":      sentAs("ProvinceDemand.cost"),

	// To everybody, but the votes only once they are counted, see "What a Congress shows" in anti-cheat.md.
	"diplomacy.Congress.every":     withheld("the rules, which are in the content"),
	"diplomacy.Congress.voting":    withheld("the same"),
	"diplomacy.Congress.end":       withheld("the length of the match, which the lobby shows"),
	"diplomacy.Congress.nations":   withheld("the rules, which are in the content"),
	"diplomacy.Congress.least":     sentAs("Delegate.votes"),
	"diplomacy.Congress.revision":  withheld("tells that somebody voted"),
	"diplomacy.Congress.proposals": decidedInside(),
	"diplomacy.Congress.motion":    decidedInside(),
	"diplomacy.Congress.ballots":   decidedInside(),
	"diplomacy.Congress.delegates": decidedInside(),
	"diplomacy.Congress.last":      decidedInside(),
	"diplomacy.Congress.pending":   withheld("the result says it"),
	"diplomacy.Congress.force":     decidedInside(),
	"diplomacy.Congress.until":     sentAs("Congress.until_tick"),
	"diplomacy.Resolution.Kind":    sentAs("Resolution.kind"),
	// Whether the viewer may vote follows from them.
	"diplomacy.Resolution.Proposer": sentAs("Resolution.proposer", "Congress.may_vote"),
	"diplomacy.Resolution.Target":   sentAs("Resolution.nation", "Congress.may_vote"),
	"diplomacy.Resolution.Province": sentAs("Resolution.province"),
	"diplomacy.ballot.nation":       withheld("tells who has voted. The view of each nation has its own vote"),
	"diplomacy.ballot.favour":       sentAs("Congress.favour"), // Only to the nation itself.
	"diplomacy.delegate.nation":     sentAs("Delegate.nation"),
	"diplomacy.delegate.brought":    withheld("the order of the proposals follows from it"),
	"diplomacy.delegate.wins":       sentAs("Delegate.wins"),
	"diplomacy.Outcome.Resolution":  decidedInside(),
	"diplomacy.Outcome.Session":     sentAs("ResolutionResult.session"),
	"diplomacy.Outcome.Verdict":     sentAs("ResolutionResult.verdict"),
	"diplomacy.Outcome.Tick":        sentAs("ResolutionResult.tick"),
	"diplomacy.Outcome.Votes":       decidedInside(),
	"diplomacy.Vote.Nation":         sentAs("DelegateVote.nation"),
	"diplomacy.Vote.Weight":         sentAs("DelegateVote.votes"),
	"diplomacy.Vote.Favour":         sentAs("DelegateVote.favour"),

	"diplomacy.Treaties.knowledge": withheld("the technology of all nations, which package tech holds"),

	"tech.Tech.rules":    withheld("the rules, which are in the content"),
	"tech.Tech.nations":  decidedInside(),
	"tech.Tech.revision": withheld("tells how much all nations research"),
	"tech.Tech.changed":  withheld("a function"),

	// All of this goes only to the nation itself.
	"tech.nation.id":    withheld("internal ID"),
	"tech.nation.fx":    withheld("the content says what each technology does"),
	"tech.nation.known": sentAs("Technology.known", "TechnologyDelta.learned"),
	"tech.nation.queue": sentAs("Research.technology", "Research.wait"),
	"tech.nation.begun": sentAs("Research.done", "UnknownTechnology.done", "Research.money_left", "Research.paper_left"),
	// It depends on what the contacts of the nation know. See "What discounts reveal" in anti-cheat.md.
	"tech.nation.discounts": sentAs("UnknownTechnology.discount_percent"),

	"espionage.Espionage.rules":    withheld("the rules, which are in the content"),
	"espionage.Espionage.nations":  decidedInside(),
	"espionage.Espionage.revision": withheld("tells how much all nations spy"),

	// All of this goes only to the nation itself. Nobody is ever told of the spies of another, but for the report of
	// one that was caught.
	"espionage.nation.id":      withheld("internal ID"),
	"espionage.nation.spies":   decidedInside(),
	"espionage.nation.last":    withheld("the numbers of the spies show it"),
	"espionage.nation.sights":  sentAs("HexRun.visible"),
	"espionage.nation.entries": decidedInside(),
	"espionage.nation.told":    withheld("the number of the last report shows it"),

	"espionage.spy.number":     sentAs("Spy.id", "EspionageDelta.removed_spies"),
	"espionage.spy.skill":      sentAs("Spy.skill", "SpyChance.success_percent"),
	"espionage.spy.duty":       sentAs("Spy.mission"),
	"espionage.spy.target":     sentAs("Spy.nation"),
	"espionage.spy.province":   sentAs("Spy.province"),
	"espionage.spy.technology": sentAs("Spy.technology"),
	"espionage.spy.until":      sentAs("Spy.end_tick"),

	"espionage.Entry.Number":     sentAs("SpyReport.number", "EspionageDelta.removed_reports"),
	"espionage.Entry.Tick":       sentAs("SpyReport.tick"),
	"espionage.Entry.Outcome":    sentAs("SpyReport.outcome"),
	"espionage.Entry.Mission":    sentAs("SpyReport.mission"),
	"espionage.Entry.Nation":     sentAs("SpyReport.nation"),
	"espionage.Entry.Spy":        sentAs("SpyReport.spy"),
	"espionage.Entry.Province":   sentAs("SpyReport.province"),
	"espionage.Entry.Technology": sentAs("SpyReport.technology"),
	"espionage.Entry.Captured":   sentAs("SpyReport.captured"),
	"espionage.Entry.Until":      sentAs("SpyReport.until_tick"),

	"calendar.Calendar.days": withheld("public, but the view has no place for it yet"),

	"events.Events.content": withheld("the rules, which are in the content"),
	"events.Events.history": decidedInside(),

	"events.Events.revision": withheld("tells that something happened to somebody"),
	// Only to the actors that may know of the event, see "What historical events show" in anti-cheat.md.
	"events.record.key":   sentAs("EventQuestion.event", "HistoricalEvent.event"),
	"events.record.times": withheld("the view has only the last time"),
	// To the first actor, and to others the time at which they were touched.
	"events.record.last": sentAs("EventQuestion.asked_tick", "EventQuestion.deadline_tick", "HistoricalEvent.tick"),
	// Only to the first actor, and so is the answer.
	"events.record.open":      sentAs("EventQuestion.choices", "EventQuestion.default_choice"),
	"events.record.answer":    sentAs("HistoricalEvent.choice"),
	"events.record.byDefault": sentAs("HistoricalEvent.by_default"),
	"events.record.touched":   sentAs("HistoricalEvent.tick"), // To each actor only its own.
}

// ownFields are the fields of the view that come from vision itself and not from a field of the
// world.
var ownFields = []string{
	"ViewSnapshot.sequence", "ViewSnapshot.tick", "HexRun.column", "HexRun.row", "HexRun.visible",
	"HexRun.last_seen_tick", "Unit.id",
	"ViewDelta.sequence", "ViewDelta.tick", "ViewDelta.removed_units", "HexChange.stretches",
	"HexChange.visible", "HexChange.last_seen_tick", "UnitMove.id",
	"TradePartner.nation",
	// From the content.
	"Technology.needed", "UnknownTechnology.technology", "UnknownTechnology.money", "UnknownTechnology.paper",
	"Espionage.recruit_price", "Espionage.most_spies", "SpyMissionTerms.mission", "SpyMissionTerms.price",
	"SpyMissionTerms.minutes", "SpyChance.mission",
	// Without the counter-spies of anybody, so it is the least that it can be.
	"SpyChance.least_capture_percent",
	"Construction.needed", "Survey.needed", "CapitalMove.needed", "ProvinceEconomy.slots", "BuildingChoice.building",
	// Worked out from the nation's own provinces, buildings and technologies, and from the content.
	"ProvinceEconomy.load_base", "ProvinceEconomy.load_population", "ProvinceEconomy.load_culture",
	"Governance.capacity", "Governance.overextension_percent", "Governance.tax_efficiency_percent",
	"Governance.army_upkeep_percent",
	"Recruitment.wait", "ProvinceEconomy.harbour", "UnitTerms.unit", "UnitTerms.minutes", "UnitTerms.people",
	"UnitTerms.strength", "UnitTerms.locked",
	// From the calendar, which is public, and from the nation's own relations.
	"Congress.session", "Congress.vote_tick", "Congress.decide_tick", "Congress.silent_favour",
}

// This is the check that task P3-02 asks for.
func TestEveryFieldHasADecision(t *testing.T) {
	for _, problem := range checkDecisions(roots, decisions) {
		t.Error(problem)
	}
}

// checkDecisions returns what is wrong with the decisions for some types.
func checkDecisions(roots []reflect.Type, decisions map[string]decision) []string {
	var problems []string
	used := map[string]bool{}
	queue := slices.Clone(roots)
	seen := map[reflect.Type]bool{}
	for len(queue) > 0 {
		typ := queue[0]
		queue = queue[1:]
		if seen[typ] {
			continue
		}
		seen[typ] = true
		// The name of a generic type goes on with its arguments, such as table[...].
		name, _, _ := strings.Cut(typ.Name(), "[")
		for field := range typ.Fields() {
			key := path.Base(typ.PkgPath()) + "." + name + "." + field.Name
			used[key] = true
			d := decisions[key]
			if d.empty() {
				problems = append(problems, noDecision(key))
			} else if d.inside {
				inner := structsIn(field.Type)
				if len(inner) == 0 {
					problems = append(problems, fmt.Sprintf(
						"%s holds no structs, so decidedInside() decides nothing. Use sentAs or withheld.", key))
				}
				queue = append(queue, inner...)
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(decisions)) {
		if !used[key] {
			problems = append(problems, fmt.Sprintf(
				"%s has a decision but was not found in the world. Remove or rename its entry in decisions.", key))
		}
	}
	return problems
}

func noDecision(key string) string {
	return fmt.Sprintf(`%[1]s has no recorded decision to send or withhold it. Players do not get it now.
Add one line for it to decisions in server/internal/sim/vision/decisions_test.go:
  - to keep it hidden, which is the right choice when in doubt:
        %[1]q: withheld("why no player gets it"),
  - if it only holds structs whose fields should be decided one by one:
        %[1]q: decidedInside(),
  - to show it to players, read "Fog of war" in docs/design/anti-cheat.md, add a field to the view in
    proto/imperyalismo/v1/server.proto, run make generate, fill it in in view.go or economy.go only
    for those who may know it, send its changes in feed.go, keep the old value in memory.go if it can change out of sight, and add:
        %[1]q: sentAs("Message.field"),`, key)
}

// structsIn returns the struct types that a value of a type can hold directly or in lists.
func structsIn(typ reflect.Type) []reflect.Type {
	switch typ.Kind() {
	case reflect.Struct:
		return []reflect.Type{typ}
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return structsIn(typ.Elem())
	case reflect.Map:
		return append(structsIn(typ.Key()), structsIn(typ.Elem())...)
	}
	return nil
}

// The other direction: nothing is in the view that no decision mentions.
func TestEveryViewFieldComesFromADecision(t *testing.T) {
	inView := slices.Concat(
		viewFields((*pb.ViewSnapshot)(nil).ProtoReflect().Descriptor()),
		viewFields((*pb.ViewDelta)(nil).ProtoReflect().Descriptor()),
	)
	decided := slices.Clone(ownFields)
	for _, d := range decisions {
		decided = append(decided, d.sentAs...)
	}
	for _, field := range inView {
		if !slices.Contains(decided, field) {
			t.Errorf("players get %s, but no decision mentions it. Add it to the sentAs of the field of the world "+
				"that it shows, or to ownFields if it shows none.", field)
		}
	}
	for _, field := range decided {
		if !slices.Contains(inView, field) {
			t.Errorf("a decision mentions %s, which is not in the view", field)
		}
	}
}

// viewFields returns the fields of a message and of the messages in it, except those that only hold
// messages.
func viewFields(message protoreflect.MessageDescriptor) []string {
	var fields []string
	for i := range message.Fields().Len() {
		field := message.Fields().Get(i)
		if field.Message() != nil {
			fields = append(fields, viewFields(field.Message())...)
		} else {
			fields = append(fields, string(message.Name())+"."+string(field.Name()))
		}
	}
	return fields
}

type (
	plantedWorld struct {
		towns map[plantedKey]*[]plantedTown
		ports [2]int
	}
	plantedKey  struct{ good string }
	plantedTown struct{ stock int }
)

func TestNewFieldsAreFound(t *testing.T) {
	_ = plantedWorld{towns: nil, ports: [2]int{}} // Only their types matter.
	_ = plantedTown{stock: 0}
	_ = plantedKey{good: ""}
	planted := []reflect.Type{reflect.TypeFor[plantedWorld]()}
	towns, ports := decidedInside(), withheld("a reason")
	for _, tt := range []struct {
		name      string
		decisions map[string]decision
		want      []string // The start of each problem.
	}{
		{"nothing decided", nil, []string{
			"vision.plantedWorld.towns has no recorded", "vision.plantedWorld.ports has no recorded",
		}},
		{"new fields deeper down", map[string]decision{
			"vision.plantedWorld.towns": towns, "vision.plantedWorld.ports": ports,
		}, []string{"vision.plantedKey.good has no recorded", "vision.plantedTown.stock has no recorded"}},
		{"withheld as a whole", map[string]decision{
			"vision.plantedWorld.towns": withheld("a reason"), "vision.plantedWorld.ports": ports,
		}, nil},
		{"no reason", map[string]decision{
			"vision.plantedWorld.towns": withheld(""), "vision.plantedWorld.ports": ports,
		}, []string{"vision.plantedWorld.towns has no recorded"}},
		{"nothing inside, and a field that is gone", map[string]decision{
			"vision.plantedWorld.towns": withheld("a reason"), "vision.plantedWorld.ports": decidedInside(),
			"vision.plantedWorld.forts": ports,
		}, []string{"vision.plantedWorld.ports holds no structs", "vision.plantedWorld.forts has a decision but"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			problems := checkDecisions(planted, tt.decisions)
			if len(problems) != len(tt.want) {
				t.Fatalf("%d problems, want %d: %q", len(problems), len(tt.want), problems)
			}
			for i, want := range tt.want {
				if !strings.HasPrefix(problems[i], want) {
					t.Errorf("problem %d is %q, want %q", i, problems[i], want)
				}
			}
		})
	}
	// The message must say what to do without a look at this file.
	message := noDecision("world.Town.Stock")
	for _, part := range []string{
		"decisions_test.go", `"world.Town.Stock": withheld(`, `"world.Town.Stock": sentAs(`, "server.proto", "view.go",
	} {
		if !strings.Contains(message, part) {
			t.Errorf("the message does not mention %s", part)
		}
	}
}
