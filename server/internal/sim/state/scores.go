package state

import (
	"cmp"
	"math"
	"math/big"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file measures the nations for their scores. What each measure means is in the Score section of
// docs/design/gameplay.md. Package victory turns the measures into scores.

// newBoard returns a board without samples, with the rules in the content.
func newBoard(set *content.Set) (*victory.Board, error) {
	rules, err := victory.NewRules(set)
	if err != nil {
		return nil, err
	}
	return victory.NewBoard(rules), nil
}

// Scores returns the scores of the nations that are still in the game, the best first. It changes nothing and is right at
// the end of any tick. The scores are secret: they say how strong hidden armies and treasuries are.
func (s *State) Scores() ([]victory.Score, error) {
	list, err := s.measures()
	if err != nil {
		return nil, err
	}
	return s.Board.Rules().Score(list), nil
}

// Measures returns what the nations that are still in the game are scored by, by ID. It is for tools that ask why a nation is
// ahead, changes nothing, and is as secret as the scores.
func (s *State) Measures() ([]victory.Measures, error) { return s.measures() }

// runScores notes every hour how the nations do, after those who lost in this tick are out, and in a match without an end
// their places when a season is over. Players see it hours later.
func runScores(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	if _, over := s.Roll.Over(); over {
		return nil
	}
	scores, err := s.Scores()
	if err != nil {
		return err
	}
	s.Board.Record(tick, scores)
	if s.endTick == 0 {
		s.Board.EndSeason(tick, scores)
	}
	if tick%victory.Day == 0 {
		s.Archive.Note(tick, scores)
	}
	return nil
}

// runTime ends a timed match at its last tick. The nation with the best score wins. A match from a server that did not end
// matches yet can be past that tick.
func (s *State) runTime(tick kernel.Tick) error {
	if s.endTick == 0 || tick < s.endTick {
		return nil
	}
	scores, err := s.Scores()
	if err != nil {
		return err
	}
	if tick%victory.Day == 0 { // No sample follows the end.
		s.Archive.Note(tick, scores)
	}
	var winner world.NationID
	if len(scores)+s.Roll.Len() > 1 { // Nobody wins by being alone.
		winner = scores[0].Nation
	}
	s.Roll.TimeUp(tick, winner)
	return nil
}

// Results returns how each seat did, and what happened in the match that everybody knew at that time. All of it follows
// from the state in which the match ended, so it is the same whenever and wherever it is worked out. Before the end it is
// secret.
func (m *Match) Results() (victory.Results, error) {
	s := m.State()
	scores, err := s.Scores()
	if err != nil {
		return victory.Results{}, err
	}
	var r victory.Results
	for _, p := range victory.Rank(scores, s.Roll.Falls()) {
		r.Ranking = append(r.Ranking, victory.Result{
			Seat: s.seatOf(p.Nation), Rank: p.Rank, Economy: p.Score.Economy, Diplomacy: p.Score.Diplomacy, Military: p.Score.Military,
		})
	}
	for x := range s.Annals.All() {
		r.Events = append(r.Events, victory.Event{Tick: x.Tick, Kind: victory.Annexation, Seat: s.seatOf(x.Nation), Other: s.seatOf(x.By)})
	}
	for _, x := range s.Archive.Adopted() {
		province, _ := s.World.Province(x.Province) // None but for a claim.
		r.Events = append(r.Events, x.Event(s.seatOf, province.Key))
	}
	slices.SortStableFunc(r.Events, func(a, b victory.Event) int { return cmp.Compare(a.Tick, b.Tick) })
	for _, day := range s.Archive.Days() {
		for _, x := range day.Nations {
			r.Days = append(r.Days, victory.DayTotal{Tick: day.Tick, Seat: s.seatOf(x.Nation), Total: x.Points})
		}
	}
	return r, nil
}

// seatOf returns the seat of a nation that has or had one.
func (s *State) seatOf(nation world.NationID) kernel.Seat {
	return kernel.Seat(slices.Index(s.seats[:], nation) + 1) //nolint:gosec // At most 16.
}

// measures returns what each nation is scored by that is still in the game, by ID.
func (s *State) measures() ([]victory.Measures, error) {
	nations := s.delegates()
	list := make([]victory.Measures, 0, len(nations))
	of := map[world.NationID]*victory.Measures{} // For lookup only.
	for _, id := range nations {
		nation, _ := s.World.Nation(id)
		land, _ := s.World.Content().Nations.Get(nation.Key)
		reputation, _ := s.Relations.Reputation(id)
		list = append(list, victory.Measures{
			Nation: id, Start: int64(len(land.Provinces)), Income: int64(s.Economy.Finances(s.Ledger, id).Income), Reputation: reputation,
			Congress: s.Congress.Wins(id), War: s.Wars.Earned(id),
		})
		of[id] = &list[len(list)-1] // The list has room for all, so it stays where it is.
	}
	s.measureWorth(of)
	s.measureBonds(of)
	rations := s.measureUnits(of)
	if err := s.measureSupplies(of, rations); err != nil {
		return nil, err
	}
	return list, nil
}

// measureUnits adds up the strength of the units and counts the provinces that are defended where another nation or a
// ship can come. It returns what the units of each nation eat in an economy tick.
func (s *State) measureUnits(of map[world.NationID]*victory.Measures) map[world.NationID]kernel.Quantity {
	units := s.World.Content().Units
	rations := map[world.NationID]kernel.Quantity{} // For lookup only.
	guarded := map[world.ProvinceID]bool{}          // For lookup only.
	for u := range s.World.Units() {
		m := of[u.Owner]
		if m == nil {
			continue
		}
		kind, _ := units.Get(u.Type)
		rations[u.Owner] += kernel.Quantity(kind.Food) // Far too few units to overflow.
		if kind.Class == "" || kind.Class == content.ClassTransport {
			continue
		}
		m.Strength += int64(u.Strength)
		if at := s.World.Tile(u.Hex).Province; at != 0 && !kind.Naval() && u.Carrier == 0 {
			if p, _ := s.World.Province(at); p.Owner == u.Owner {
				guarded[at] = true
			}
		}
	}
	for p := range s.World.Provinces() {
		if m := of[p.Owner]; m != nil && p.Occupier == 0 && (guarded[p.ID] || s.Economy.Fortified(p.ID)) && s.borders(p) {
			m.Borders++
		}
	}
	return rations
}

// borders reports whether a province touches water, or land that is not of the same owner.
func (s *State) borders(p world.Province) bool {
	if s.Economy.Coastal(p.ID) {
		return true
	}
	for _, id := range s.Economy.LandNeighbours(p.ID) {
		if next, _ := s.World.Province(id); next.Owner != p.Owner {
			return true
		}
	}
	return false
}

// measureBonds measures treaties and vassals. A partner counts by its people, and once, however many treaties there are. A
// vassal of the nation counts only as a vassal. Nations that it annexed and minor nations that joined it count like one.
func (s *State) measureBonds(of map[world.NationID]*victory.Measures) {
	people := map[world.NationID]int64{} // For lookup only.
	for p := range s.World.Provinces() {
		if of[p.Owner] != nil {
			people[p.Owner] += int64(s.Economy.Population(p.ID)) // The rules of the economy keep the sum in range.
		}
	}
	for _, id := range s.delegates() {
		partners := s.Treaties.Partners(id)
		for _, other := range s.delegates() {
			if partners&(1<<other) != 0 && s.Treaties.Overlord(other) != id {
				of[id].Treaties += people[other]
			}
		}
	}
	for _, v := range s.Treaties.Vassals() {
		if m := of[v.Overlord]; m != nil {
			m.Vassals++
		}
	}
	for x := range s.Annals.All() {
		if m := of[x.By]; m != nil {
			m.Vassals++
		}
	}
	for _, heir := range s.Courts.Joined() {
		if m := of[heir]; m != nil {
			m.Vassals++
		}
	}
}

// measureSupplies measures how long the food of each nation lasts for its people and units, and how much it has of the
// luxuries that its people want. Neither counts beyond the hours that the rules name.
func (s *State) measureSupplies(of map[world.NationID]*victory.Measures, rations map[world.NationID]kernel.Quantity) error {
	supplies, err := s.Economy.Supplies(s.World, s.Ledger)
	if err != nil {
		return err
	}
	hours := s.Board.Rules().SupplyHours()
	// full returns the stock that counts, and the one that would count in full.
	full := func(stock, wanted kernel.Quantity) (counts, most kernel.Quantity) {
		most, err := wanted.Scale(hours*int64(kernel.Governance/kernel.Economy), 1)
		if err != nil {
			most = math.MaxInt64
		}
		return min(stock, most), most
	}
	for _, x := range supplies {
		m := of[x.Nation]
		if m == nil {
			continue
		}
		wanted, err := x.FoodWanted.Add(rations[x.Nation])
		if err != nil {
			return err
		}
		if food, most := full(x.Food, wanted); most > 0 {
			lasts, err := food.Scale(hours*int64(kernel.One), int64(most)) // Never more than the hours.
			if err != nil {
				return err
			}
			m.FoodSecurity = int64(lasts)
		}
		luxuries, _ := full(x.Luxuries, x.LuxuryWanted)
		m.LuxurySupply = int64(luxuries)
	}
	return nil
}

// measureWorth adds up what the nations own, in money and goods, wherever it is, less what they owe.
func (s *State) measureWorth(of map[world.NationID]*victory.Measures) {
	sums := map[world.NationID]*big.Int{} // In millionths of a ducat, without a limit. For lookup only.
	for _, id := range s.delegates() {
		sums[id] = new(big.Int)
	}
	add := func(nation world.NationID, asset economy.Asset, amount kernel.Quantity) {
		sum := sums[nation]
		if sum == nil {
			return
		}
		price := int64(kernel.One) // Of a ducat.
		if asset != economy.Money {
			price = s.Market.Reference(asset)
		}
		value := big.NewInt(int64(amount))
		sum.Add(sum, value.Mul(value, big.NewInt(price)))
	}
	account := func(nation world.NationID, from economy.Account) {
		for asset, amount := range s.Ledger.Balances(from) {
			add(nation, asset, amount)
		}
	}
	for n := range s.World.Seated() {
		for asset, amount := range s.Ledger.Balances(economy.NationAccount(n.ID)) {
			if asset != economy.Money {
				add(n.ID, asset, amount)
			}
		}
		add(n.ID, economy.Money, s.Economy.Finances(s.Ledger, n.ID).Treasury) // Less its debt.
		if fund, ok := s.Economy.CapitalFund(n.ID); ok {
			account(n.ID, fund)
		}
	}
	s.Market.SetAside(add)
	s.Treaties.SetAside(add)
	s.Treaties.Debts(func(debtor world.NationID, left kernel.Quantity) { add(debtor, economy.Money, -left) })
	for p := range s.World.Provinces() {
		s.Economy.Built(p.ID, func(asset economy.Asset, amount kernel.Quantity) { add(p.Owner, asset, amount) })
		for _, unfinished := range []func(world.ProvinceID) (world.NationID, []economy.Account){s.Economy.Unfinished, s.Military.Training} {
			nation, accounts := unfinished(p.ID)
			for _, from := range accounts {
				account(nation, from)
			}
		}
	}
	for _, id := range s.delegates() {
		sum, m := sums[id], of[id]
		sum.Quo(sum, big.NewInt(int64(kernel.One)))
		switch {
		case sum.IsInt64():
			m.NetWorth = sum.Int64()
		case sum.Sign() > 0:
			m.NetWorth = math.MaxInt64
		}
	}
}
