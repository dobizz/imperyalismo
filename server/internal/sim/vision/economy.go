package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Books is the economy that belongs to the world of a [Vision].
type Books struct {
	Economy *economy.Economy
	Ledger  *economy.Ledger
	// Marches may be nil, and then no unit is on its way.
	Marches Marches
	// Orders may be nil, and then no unit has an order.
	Orders Orders
	// Supplies may be nil, and then every unit is supplied.
	Supplies Supplies
	// Market may be nil, and then no view has one.
	Market Market
	// Tech may be nil, and then no view has a technology part.
	Tech *tech.Tech
	// Espionage may be nil, and then no view has such a part and nobody sees through spies.
	Espionage Espionage
	// Embassies may be nil, and then no view says anything about another nation through one.
	Embassies Embassies
	// Contracts may be nil, and then no view has a subsidy or loan.
	Contracts Contracts
	// Sieges may be nil, and then no view has a siege.
	Sieges Sieges
	// Blockades may be nil, and then no view has a blockade.
	Blockades Blockades
	// Standing may be nil, and then no view has standing orders.
	Standing Standing
	// Wars may be nil, and then no view says anything about wars or occupations.
	Wars Wars
	// Armies may be nil, and then no view says anything about recruitment or the reach of supply.
	Armies Armies
	// Duties may be nil, and then no view has pacts, notices or calls.
	Duties Duties
	// Peace may be nil, and then no view has war points or peace conferences.
	Peace Peace
	// Minors may be nil, and then no view says anything about a minor nation, not even that there is a war with it.
	Minors Minors
	// Vassals has the vassals and the annexed nations.
	Vassals Vassals
	// Eliminations may be nil, and then no view says who has lost.
	Eliminations Eliminations
	// Congress may be nil, and then no view has one.
	Congress Congress
	// Scoreboard may be nil, and then no view says anything about scores.
	Scoreboard Scoreboard
	// Events may be nil, and then no view has a historical event.
	Events Events
	// Relations may be nil, and then no view says how the nations stand.
	Relations Relations
	// Treaties may be nil, and then no view has treaties or proposals.
	Treaties Treaties
	// News may be nil, and then the journals miss what the rules did, trades, and that a unit was disbanded, and nobody
	// is told whom its units struck and how those went that are gone.
	News News
}

// Follow makes the vision show each nation its own economy, from now on in every update. Without it no
// view has one.
func (v *Vision) Follow(books Books) {
	v.books = books
	v.readBooks()
	v.readMarket()
	v.updateTechnology()
	v.readEspionage()
	v.readEmbassies()
	v.readContracts()
	v.readSieges()
	v.readBlockades()
	v.readStanding()
	v.readWarfare()
	v.readOccupations()
	v.readObligations()
	v.readMinors() // Before the relations.
	v.readRelations()
	v.readTreaties()
	v.readPeace()
	v.readVassals()
	v.readEliminations()
	v.readScoreboard() // After the eliminations.
	v.readCongress()
	v.readEvents()
	v.readMarches(v.state.units)
	v.readOrders(v.state.units)
	v.openJournals()
}

// updateEconomy looks at the economy again if anything in it, or the owner of a province, has changed.
func (v *Vision) updateEconomy(newOwners bool) {
	if v.books.Economy == nil {
		return
	}
	if newOwners || v.books.Economy.Revision() != v.economyRevision || v.books.Ledger.Revision() != v.ledgerRevision ||
		v.books.Armies != nil && v.books.Armies.Revision() != v.armiesRevision {
		v.readBooks()
	}
	v.updateTechnology()
}

// readBooks makes the economy part of every view. It is made once for all connections of a nation, and
// what did not change stays the same object, so that a feed finds the difference at once.
func (v *Vision) readBooks() {
	v.economyRevision, v.ledgerRevision = v.books.Economy.Revision(), v.books.Ledger.Revision()
	if v.books.Armies != nil {
		v.armiesRevision = v.books.Armies.Revision()
	}
	report := v.books.Economy.Reporter(v.world, v.books.Ledger)
	for id, s := range v.nations {
		if s != nil && !s.minor {
			nation := world.NationID(id) //nolint:gosec // An index.
			now := v.viewEconomy(report(nation))
			v.viewRecruits(now, nation)
			s.economy = reuse(s.economy, now)
		}
	}
}

// reuse returns the economy with those parts of an older one that are the same.
func reuse(before, now *pb.Economy) *pb.Economy {
	if before == nil {
		return now
	}
	same := len(before.GetProvinces()) == len(now.GetProvinces())
	for i, p := range now.GetProvinces() {
		at, ok := slices.BinarySearchFunc(before.GetProvinces(), p, compareProvinces)
		if ok && equalProvinces(before.GetProvinces()[at], p) {
			now.Provinces[i] = before.GetProvinces()[at]
		} else {
			same = false
		}
	}
	if same && equalFinances(before.GetFinances(), now.GetFinances()) &&
		equalTransport(before.GetTransport(), now.GetTransport()) &&
		equalGovernance(before.GetGovernance(), now.GetGovernance()) &&
		slices.EqualFunc(before.GetStock(), now.GetStock(), equalStock) &&
		slices.EqualFunc(before.GetFlows(), now.GetFlows(), equalFlows) &&
		slices.EqualFunc(before.GetUnitTerms(), now.GetUnitTerms(), equalTerms) {
		return before
	}
	return now
}

// The numbers of these in package economy are its own business, so each has its place here.
var (
	viewStages = [...]pb.SolvencyStage{
		economy.Solvent:   pb.SolvencyStage_SOLVENCY_STAGE_SOLVENT,
		economy.InDebt:    pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT,
		economy.Insolvent: pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT,
		economy.Bankrupt:  pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT,
	}
	viewHunger = [...]pb.HungerStage{
		economy.Fed:      pb.HungerStage_HUNGER_STAGE_FED,
		economy.Hungry:   pb.HungerStage_HUNGER_STAGE_HUNGRY,
		economy.Rioting:  pb.HungerStage_HUNGER_STAGE_RIOTING,
		economy.Starving: pb.HungerStage_HUNGER_STAGE_STARVING,
	}
	viewLimits = [...]pb.BuildingLimit{
		economy.NoProduct:    pb.BuildingLimit_BUILDING_LIMIT_UNSPECIFIED,
		economy.NoLimit:      pb.BuildingLimit_BUILDING_LIMIT_NONE,
		economy.LackOfLabour: pb.BuildingLimit_BUILDING_LIMIT_LABOUR,
		economy.LackOfInput:  pb.BuildingLimit_BUILDING_LIMIT_INPUT,

		economy.Sabotaged:       pb.BuildingLimit_BUILDING_LIMIT_SABOTAGE,
		economy.LackOfTransport: pb.BuildingLimit_BUILDING_LIMIT_TRANSPORT,
	}
	viewConnections = [...]pb.Connection{
		economy.NoLink:       pb.Connection_CONNECTION_NO_LINK,
		economy.Blockaded:    pb.Connection_CONNECTION_BLOCKADED,
		economy.ByCapital:    pb.Connection_CONNECTION_CAPITAL,
		economy.ByLand:       pb.Connection_CONNECTION_LAND,
		economy.BySea:        pb.Connection_CONNECTION_SEA,
		economy.ByLandAndSea: pb.Connection_CONNECTION_SEA,
	}
	viewWaits = [...]pb.WaitReason{
		economy.NoWait:         pb.WaitReason_WAIT_REASON_UNSPECIFIED,
		economy.WaitForTurn:    pb.WaitReason_WAIT_REASON_TURN,
		economy.WaitForGoods:   pb.WaitReason_WAIT_REASON_RESOURCES,
		economy.WaitForCredit:  pb.WaitReason_WAIT_REASON_INSOLVENT,
		economy.WaitForFood:    pb.WaitReason_WAIT_REASON_HUNGER,
		economy.WaitForWorkers: pb.WaitReason_WAIT_REASON_WORKERS,

		economy.WaitForLiberation: pb.WaitReason_WAIT_REASON_OCCUPIED,
	}
)

// viewEconomy turns the report about a nation into what that nation sees. Like the rest of the view it is
// an allow-list.
func (v *Vision) viewEconomy(r economy.Report) *pb.Economy {
	e := &pb.Economy{
		Finances: &pb.Finances{
			Money: int64(r.Money), Debt: int64(r.Debt), Income: int64(r.Finances.Income),
			CreditLimit: int64(r.Finances.CreditLimit), Stage: viewStages[r.Finances.Stage],
			BankruptTick: uint32(r.BankruptAt), //nolint:gosec // 32 bits last 27 years.
		},
		Stock: viewAmounts(r.Stock),
		Transport: &pb.Transport{
			LandUsed: int64(r.Transport.LandUsed), Land: int64(r.Transport.Land),
			SeaUsed: int64(r.Transport.SeaUsed), Sea: int64(r.Transport.Sea),
		},
		Governance: viewGovernance(r.Governance),
	}
	for _, f := range r.Flows {
		e.Flows = append(e.Flows, &pb.Flow{
			Good: viewAsset(f.Asset), Reason: pb.FlowReason(f.Reason), // The numbers are the same.
			Gained: int64(f.Gained), Lost: int64(f.Lost),
		})
	}
	for i := range r.Provinces {
		e.Provinces = append(e.Provinces, v.viewProvince(&r.Provinces[i]))
	}
	slices.SortFunc(e.Provinces, compareProvinces) // For reuse and economyDelta.
	return e
}

//nolint:gosec // Slots, workers, ticks of work and shares are small and never negative.
func (v *Vision) viewProvince(r *economy.ProvinceReport) *pb.ProvinceEconomy {
	at, _ := v.world.Province(r.ID)
	p := &pb.ProvinceEconomy{
		Province: at.Key, Connection: viewConnections[r.Connection],
		Slots: uint32(r.Slots), FreeSlots: uint32(r.FreeSlots),
		Laborers: int64(r.People.Laborers), Artisans: int64(r.People.Artisans), Masters: int64(r.People.Masters),
		Hunger: viewHunger[r.People.Hunger], Unfed: uint32(r.People.Unfed), Wanting: uint32(r.People.Wanting),
		Labour: int64(r.Labour), LabourUsed: int64(r.LabourUsed),
		LabourLostToHunger: int64(r.LostToHunger), LabourLostToWants: int64(r.LostToWants),
		ArtisanTraining: viewTraining(r.People.TrainArtisans, r.Artisans),
		MasterTraining:  viewTraining(r.People.TrainMasters, r.Masters),
		Survey:          viewSurvey(r.Survey),
		CapitalMove:     viewCapitalMove(r.Move),
		Deposits:        viewDeposits(r.Deposits),
		Unrest:          uint32(r.Unrest), UnrestPerHour: int32(r.UnrestPerHour),
		LoadBase: uint32(r.Load.Base), LoadPopulation: uint32(r.Load.Population),
		LoadDistance: uint32(r.Load.Distance), LoadNew: uint32(r.Load.New), LoadCulture: uint32(r.Load.Culture),
	}
	for _, b := range r.Buildings {
		building := &pb.Building{
			Building: b.Key, Good: string(b.Good), Share: uint32(b.Level), Limit: viewLimits[b.Limit],
			Lacking: string(b.Lacking), Made: viewAmounts(b.Made),
		}
		if b.New {
			building.Limit = pb.BuildingLimit_BUILDING_LIMIT_NEW
		}
		p.Buildings = append(p.Buildings, building)
	}
	for _, w := range r.Queue {
		p.Queue = append(p.Queue, &pb.Construction{
			Id: w.ID, Building: w.Building.Key, Good: string(w.Building.Good), Done: uint32(w.Done), Needed: uint32(w.Time),
			Paid: w.Paid, Wait: viewWaits[w.Wait], Missing: viewAmounts(w.Missing),
		})
	}
	for _, b := range r.CanBuild {
		last := len(p.CanBuild) - 1
		if last < 0 || p.CanBuild[last].Building != b.Key {
			p.CanBuild = append(p.CanBuild, &pb.BuildingChoice{Building: b.Key})
			last++
		}
		if b.Good != "" {
			p.CanBuild[last].Goods = append(p.CanBuild[last].Goods, string(b.Good))
		}
	}
	return p
}

//nolint:gosec // Points and percentages are small and never negative.
func viewGovernance(g economy.Governance) *pb.Governance {
	return &pb.Governance{
		Load: uint32(g.Load), Capacity: uint32(g.Capacity), OverextensionPercent: uint32(g.Overextension),
		TaxEfficiencyPercent: uint32(g.TaxEfficiency), ArmyUpkeepPercent: uint32(g.ArmyUpkeep),
	}
}

func viewTraining(workers int, r economy.TrainingReport) *pb.Training {
	if workers == 0 {
		return nil
	}
	return &pb.Training{Workers: uint32(workers), Wait: viewWaits[r.Wait], Missing: viewAmounts(r.Missing)} //nolint:gosec // At most 1000.
}

func viewAmounts(list []economy.Amount) []*pb.Stock {
	var out []*pb.Stock
	for _, a := range list {
		out = append(out, &pb.Stock{Good: viewAsset(a.Asset), Amount: int64(a.Amount)})
	}
	return out
}

func viewAsset(a economy.Asset) string {
	if a == economy.Money {
		return ""
	}
	return string(a)
}

func compareStock(a, b *pb.Stock) int { return cmp.Compare(a.GetGood(), b.GetGood()) }

func equalStock(a, b *pb.Stock) bool {
	return a.GetGood() == b.GetGood() && a.GetAmount() == b.GetAmount()
}

func compareFlows(a, b *pb.Flow) int {
	return cmp.Or(cmp.Compare(a.GetGood(), b.GetGood()), cmp.Compare(a.GetReason(), b.GetReason()))
}

func equalFlows(a, b *pb.Flow) bool {
	return compareFlows(a, b) == 0 && a.GetGained() == b.GetGained() && a.GetLost() == b.GetLost()
}

func compareProvinces(a, b *pb.ProvinceEconomy) int {
	return cmp.Compare(a.GetProvince(), b.GetProvince())
}

// These compare field by field, because proto.Equal is slow and this runs after every order that
// a player gives. TestEqualLooksAtEveryField finds a field that is missing here.

func equalFinances(a, b *pb.Finances) bool {
	return a.GetMoney() == b.GetMoney() && a.GetDebt() == b.GetDebt() && a.GetIncome() == b.GetIncome() &&
		a.GetCreditLimit() == b.GetCreditLimit() && a.GetStage() == b.GetStage() && a.GetBankruptTick() == b.GetBankruptTick()
}

func equalTransport(a, b *pb.Transport) bool {
	return a.GetLandUsed() == b.GetLandUsed() && a.GetLand() == b.GetLand() &&
		a.GetSeaUsed() == b.GetSeaUsed() && a.GetSea() == b.GetSea()
}

func equalGovernance(a, b *pb.Governance) bool {
	return a.GetLoad() == b.GetLoad() && a.GetCapacity() == b.GetCapacity() &&
		a.GetOverextensionPercent() == b.GetOverextensionPercent() &&
		a.GetTaxEfficiencyPercent() == b.GetTaxEfficiencyPercent() &&
		a.GetArmyUpkeepPercent() == b.GetArmyUpkeepPercent()
}

func equalProvinces(a, b *pb.ProvinceEconomy) bool {
	return a == b || a.GetProvince() == b.GetProvince() && a.GetConnection() == b.GetConnection() &&
		a.GetUnrest() == b.GetUnrest() && a.GetUnrestPerHour() == b.GetUnrestPerHour() &&
		a.GetLoadBase() == b.GetLoadBase() && a.GetLoadPopulation() == b.GetLoadPopulation() &&
		a.GetLoadDistance() == b.GetLoadDistance() && a.GetLoadNew() == b.GetLoadNew() &&
		a.GetLoadCulture() == b.GetLoadCulture() &&
		a.GetSlots() == b.GetSlots() && a.GetFreeSlots() == b.GetFreeSlots() &&
		a.GetLaborers() == b.GetLaborers() && a.GetArtisans() == b.GetArtisans() && a.GetMasters() == b.GetMasters() &&
		a.GetHunger() == b.GetHunger() && a.GetUnfed() == b.GetUnfed() && a.GetWanting() == b.GetWanting() &&
		a.GetLabour() == b.GetLabour() && a.GetLabourUsed() == b.GetLabourUsed() &&
		a.GetLabourLostToHunger() == b.GetLabourLostToHunger() && a.GetLabourLostToWants() == b.GetLabourLostToWants() &&
		equalTraining(a.GetArtisanTraining(), b.GetArtisanTraining()) &&
		equalTraining(a.GetMasterTraining(), b.GetMasterTraining()) &&
		slices.EqualFunc(a.GetBuildings(), b.GetBuildings(), equalBuildings) &&
		slices.EqualFunc(a.GetQueue(), b.GetQueue(), equalConstructions) &&
		slices.EqualFunc(a.GetCanBuild(), b.GetCanBuild(), equalChoices) &&
		equalSurvey(a.GetSurvey(), b.GetSurvey()) && equalCapitalMove(a.GetCapitalMove(), b.GetCapitalMove()) && a.GetHarbour() == b.GetHarbour() &&
		slices.EqualFunc(a.GetRecruitment(), b.GetRecruitment(), equalRecruitments) &&
		slices.EqualFunc(a.GetDeposits(), b.GetDeposits(), equalDeposits)
}

func equalTraining(a, b *pb.Training) bool {
	return (a == nil) == (b == nil) && a.GetWorkers() == b.GetWorkers() && a.GetWait() == b.GetWait() &&
		slices.EqualFunc(a.GetMissing(), b.GetMissing(), equalStock)
}

func equalBuildings(a, b *pb.Building) bool {
	return a.GetBuilding() == b.GetBuilding() && a.GetGood() == b.GetGood() && a.GetShare() == b.GetShare() &&
		a.GetLimit() == b.GetLimit() && a.GetLacking() == b.GetLacking() &&
		slices.EqualFunc(a.GetMade(), b.GetMade(), equalStock)
}

func equalConstructions(a, b *pb.Construction) bool {
	return a.GetId() == b.GetId() && a.GetBuilding() == b.GetBuilding() && a.GetGood() == b.GetGood() &&
		a.GetDone() == b.GetDone() && a.GetNeeded() == b.GetNeeded() && a.GetPaid() == b.GetPaid() &&
		a.GetWait() == b.GetWait() && slices.EqualFunc(a.GetMissing(), b.GetMissing(), equalStock)
}

func equalChoices(a, b *pb.BuildingChoice) bool {
	return a.GetBuilding() == b.GetBuilding() && slices.Equal(a.GetGoods(), b.GetGoods())
}

// viewCapitalMove is for the owner of the province alone, like the rest of its economy.
//
//nolint:gosec // Ticks of work are small and never negative.
func viewCapitalMove(r economy.MoveReport) *pb.CapitalMove {
	if !r.Ordered {
		return nil
	}
	return &pb.CapitalMove{Done: uint32(r.Done), Needed: uint32(r.Time), Wait: viewWaits[r.Wait], Missing: viewAmounts(r.Missing)}
}

func equalCapitalMove(a, b *pb.CapitalMove) bool {
	return (a == nil) == (b == nil) && a.GetDone() == b.GetDone() && a.GetNeeded() == b.GetNeeded() &&
		a.GetWait() == b.GetWait() && slices.EqualFunc(a.GetMissing(), b.GetMissing(), equalStock)
}

// economyDelta returns what turns one economy of a nation into another, or nil if they are the same.
func economyDelta(before, now *pb.Economy) *pb.EconomyDelta {
	if before == now {
		return nil
	}
	d := &pb.EconomyDelta{}
	if !equalFinances(before.GetFinances(), now.GetFinances()) {
		d.Finances = now.GetFinances()
	}
	if !equalTransport(before.GetTransport(), now.GetTransport()) {
		d.Transport = now.GetTransport()
	}
	if !equalGovernance(before.GetGovernance(), now.GetGovernance()) {
		d.Governance = now.GetGovernance()
	}
	if !slices.EqualFunc(before.GetUnitTerms(), now.GetUnitTerms(), equalTerms) {
		d.UnitTerms = now.GetUnitTerms()
	}
	var goneStock []*pb.Stock
	d.Stock, goneStock = changes(before.GetStock(), now.GetStock(), compareStock, equalStock)
	for _, s := range goneStock {
		d.Stock = append(d.Stock, &pb.Stock{Good: s.GetGood()})
	}
	var goneFlows []*pb.Flow
	d.Flows, goneFlows = changes(before.GetFlows(), now.GetFlows(), compareFlows, equalFlows)
	for _, f := range goneFlows {
		d.Flows = append(d.Flows, &pb.Flow{Good: f.GetGood(), Reason: f.GetReason()})
	}
	var lost []*pb.ProvinceEconomy
	d.Provinces, lost = changes(before.GetProvinces(), now.GetProvinces(), compareProvinces, equalProvinces)
	for _, p := range lost {
		d.LostProvinces = append(d.LostProvinces, p.GetProvince())
	}
	if proto.Size(d) == 0 { // It changed and changed back.
		return nil
	}
	return d
}

// changes compares two lists in ascending order. It returns the entries that are new or not equal, and
// those that are gone.
func changes[T any](before, now []T, compare func(a, b T) int, equal func(a, b T) bool) (changed, gone []T) {
	for _, n := range now {
		for len(before) > 0 && compare(before[0], n) < 0 {
			gone = append(gone, before[0])
			before = before[1:]
		}
		if len(before) > 0 && compare(before[0], n) == 0 {
			if !equal(before[0], n) {
				changed = append(changed, n)
			}
			before = before[1:]
			continue
		}
		changed = append(changed, n)
	}
	return changed, append(gone, before...)
}

// onlyGone returns the part of a delta that says what is no longer there. All the rest of it is in a
// snapshot too.
func onlyGone(d *pb.EconomyDelta) *pb.EconomyDelta {
	if d == nil {
		return nil
	}
	return &pb.EconomyDelta{
		Stock: slices.DeleteFunc(slices.Clone(d.GetStock()), func(s *pb.Stock) bool { return s.GetAmount() != 0 }),
		Flows: slices.DeleteFunc(slices.Clone(d.GetFlows()), func(f *pb.Flow) bool {
			return f.GetGained() != 0 || f.GetLost() != 0
		}),
		LostProvinces: d.GetLostProvinces(),
	}
}
