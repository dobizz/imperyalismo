package state

import (
	"errors"
	"fmt"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what minor nations do: they trade, keep a garrison, take subsidies, answer proposals, and join the
// nation that courts them best or end otherwise. See "Minor nations" in docs/design/gameplay.md. The favour itself is
// in package diplomacy.

// foundMinors gives the minor nations their garrisons and money at the start of a match.
func (s *State) foundMinors() error {
	for n := range s.World.Minors() {
		if err := s.Ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(n.ID), Asset: economy.Money, Amount: s.Courts.Trade().Money,
			Reason: economy.Endowment,
		}); err != nil {
			return fmt.Errorf("start of %s: %w", n.Key, err)
		}
		units, _ := s.Courts.Garrison(n.ID)
		for range units {
			if err := s.station(n.ID); err != nil {
				return fmt.Errorf("garrison of %s: %w", n.Key, err)
			}
		}
	}
	return nil
}

// station adds a unit to the garrison of a minor nation, in its town with the fewest units, and of equal ones the
// first. No unit comes to a town that is occupied or besieged.
func (s *State) station(minor world.NationID) error {
	kind := s.Military.CheapestInfantry()
	var best world.Hex
	fewest := -1
	for p := range s.World.Provinces() {
		if p.Owner != minor || p.Occupier != 0 || s.Military.Besieged(p.ID) {
			continue
		}
		town, _ := s.World.Town(p.Town)
		here := 0
		for u := range s.World.Units() {
			if u.Owner == minor && u.Hex == town.Hex {
				here++
			}
		}
		if fewest < 0 || here < fewest {
			best, fewest = town.Hex, here
		}
	}
	if kind == "" || fewest < 0 {
		return nil
	}
	id, err := s.Military.AddUnit(s.World, minor, kind, best)
	if err != nil {
		return err
	}
	u, _ := s.World.Unit(id)
	s.Military.SetStance(u, world.HoldStance)
	return nil
}

// meetMinors lets the nations know the minor ones whose land they have seen by now.
func (s *State) meetMinors() {
	if s.Courts.Introduce(s.vision.Vision().KnownOwner) {
		s.Market.Touch()
	}
}

// tradeOfMinors renews the offers of the minor nations whose turn it is. The turns are spread over the minutes.
func (s *State) tradeOfMinors(tick kernel.Tick) error {
	rules := s.Courts.Trade()
	minutes := rules.Hours * int64(kernel.Governance/kernel.Economy)
	now := int64(tick) / int64(kernel.Economy)
	turn := int64(0)
	for n := range s.World.Minors() {
		if turn++; now%minutes != turn%minutes || s.Courts.Fate(n.ID) != diplomacy.Free {
			continue
		}
		if err := s.tradeOfMinor(tick, n.ID, rules); err != nil {
			return fmt.Errorf("trade of %s: %w", n.Key, err)
		}
	}
	return nil
}

// tradeOfMinor uses up what a minor nation has bought, takes goods from its land and offers what it has and wants. All
// of this follows from what its land shows and from its own trade.
func (s *State) tradeOfMinor(tick kernel.Tick, minor world.NationID, rules *diplomacy.TradeRules) error {
	if err := s.Market.CancelAll(s.Ledger, minor); err != nil {
		return err
	}
	account := economy.NationAccount(minor)
	for _, w := range rules.Wants {
		if have := s.Ledger.Balance(account, w.Good); have > 0 {
			if err := s.Ledger.Move(economy.Transfer{
				From: account, To: economy.Outside, Asset: w.Good, Amount: have, Reason: economy.Consumption,
			}); err != nil {
				return err
			}
		}
	}
	free := false
	for p := range s.World.Provinces() {
		if p.Owner != minor || p.Occupier != 0 {
			continue
		}
		free = true
		yields := s.Economy.Yields(s.World, p.ID)
		for _, g := range rules.Sells {
			_, suits := slices.BinarySearch(yields, g.Good)
			more := min(rules.Yield, rules.Stock-s.Ledger.Balance(account, g.Good))
			if !suits || more <= 0 {
				continue
			}
			if err := s.Ledger.Move(economy.Transfer{
				From: economy.Outside, To: account, Asset: g.Good, Amount: more, Reason: economy.Extraction,
			}); err != nil {
				return err
			}
		}
	}
	if !free {
		return nil
	}
	post := func(side trade.Side, g diplomacy.GoodPrice, units int64) error {
		if units <= 0 {
			return nil
		}
		// If the market refuses it, the minor nation does without.
		_, err := s.Market.Post(s.tradeMatch(), tick, minor, trade.Terms{
			Side: side, Good: g.Good, Quantity: kernel.Quantity(units) * kernel.One, Price: g.Price,
		})
		return err
	}
	for _, g := range rules.Sells {
		if err := post(trade.Sell, g, int64(s.Ledger.Balance(account, g.Good)/kernel.One)); err != nil {
			return err
		}
	}
	for i, g := range rules.Wants { // Each may cost an equal part of the money that is left.
		part := int64(s.Ledger.Balance(account, economy.Money)) / int64(len(rules.Wants)-i)
		if err := post(trade.Buy, g, min(rules.Demand, part/g.Price)); err != nil {
			return err
		}
	}
	return nil
}

// governMinors is the hour of the minor nations: their garrisons, their favour, and then those that join another.
func (s *State) governMinors(tick kernel.Tick) error {
	for n := range s.World.Minors() {
		most, hours := s.Courts.Garrison(n.ID)
		if s.Courts.Fate(n.ID) != diplomacy.Free || int64(tick/kernel.Tick(kernel.Governance))%hours != 0 {
			continue
		}
		have := 0
		for u := range s.World.Units() {
			if u.Owner == n.ID {
				have++
			}
		}
		if have < most {
			if err := s.station(n.ID); err != nil {
				return fmt.Errorf("garrison of %s: %w", n.Key, err)
			}
		}
	}
	if err := s.Courts.Hour(s.Ledger, s.Wars.AtWar); err != nil {
		return err
	}
	joined := false
	for n := range s.World.Minors() {
		if s.troubled(n.ID) {
			continue
		}
		heir, ok := s.Courts.Choice(n.ID, func(nation world.NationID) bool { return s.suits(nation, n.ID) })
		if !ok {
			continue
		}
		if err := s.join(tick, n.ID, heir); err != nil {
			return fmt.Errorf("%s joins nation %d: %w", n.Key, heir, err)
		}
		joined = true
	}
	if !joined {
		return nil
	}
	return s.Ledger.Check()
}

// troubled reports whether a minor nation is in a war or has an occupied province. It joins nobody then.
func (s *State) troubled(minor world.NationID) bool {
	for w := range s.Wars.All() {
		if w.Aggressor == minor || w.Defender == minor {
			return true
		}
	}
	for p := range s.World.Provinces() {
		if p.Owner == minor && p.Occupier != 0 {
			return true
		}
	}
	return false
}

// suits reports whether a minor nation would join a nation, if it had the favour.
func (s *State) suits(nation, minor world.NationID) bool {
	reputation, _ := s.Relations.Reputation(nation)
	relation, _ := s.Relations.Relation(nation, minor)
	return !s.bankrupt(nation) && reputation >= s.Courts.SuitorReputation() && relation >= 0
}

// join makes a minor nation a part of another one, which gets its land, its money and its goods. Its garrison goes
// home.
func (s *State) join(tick kernel.Tick, minor, heir world.NationID) error {
	var land []world.ProvinceID
	for p := range s.World.Provinces() {
		if p.Owner == minor {
			land = append(land, p.ID)
		}
	}
	if err := s.Market.CancelAll(s.Ledger, minor); err != nil { // What they hold goes to the heir too.
		return err
	}
	for _, id := range land {
		if err := s.Cede(id, heir, tick); err != nil {
			return err
		}
	}
	from := economy.NationAccount(minor)
	var estate []economy.Transfer
	for asset, amount := range s.Ledger.Balances(from) {
		estate = append(estate, economy.Transfer{
			From: from, To: economy.NationAccount(heir), Asset: asset, Amount: amount, Reason: economy.Annexation,
		})
	}
	if err := s.Ledger.Move(estate...); err != nil {
		return err
	}
	return s.endMinor(tick, minor, heir)
}

// endMinors ends the minor nations that have no land any more. Call it after provinces have changed hands.
func (s *State) endMinors(tick kernel.Tick) error {
	land := map[world.NationID]bool{} // For lookup only.
	for p := range s.World.Provinces() {
		land[p.Owner] = true
	}
	for n := range s.World.Minors() {
		if land[n.ID] || s.Courts.Fate(n.ID) != diplomacy.Free {
			continue
		}
		if err := s.endMinor(tick, n.ID, 0); err != nil {
			return fmt.Errorf("end of %s: %w", n.Key, err)
		}
	}
	return nil
}

// endMinor ends everything of a minor nation without land: its offers, garrison, favour, subsidies and wars. Its ID
// stays, and so does what a nation without an heir still had, which nobody can reach.
func (s *State) endMinor(tick kernel.Tick, minor, heir world.NationID) error {
	if err := s.Market.CancelAll(s.Ledger, minor); err != nil {
		return err
	}
	if err := s.Military.Dismiss(s.World, minor); err != nil {
		return err
	}
	s.Courts.End(minor, heir)
	s.Wars.Finish(minor)
	s.settleDuties(tick)
	s.Market.Touch()
	return nil
}

// conquered records that a nation took a province from another by force.
func (s *State) conquered(owner, conqueror world.NationID, id world.ProvinceID) error {
	s.Wars.Conquered(owner, conqueror, id)
	if !s.Courts.Conquered(owner, conqueror) {
		return nil
	}
	return s.Relations.Record(diplomacy.MinorConquered, conqueror, owner)
}

// replyOf lets a minor nation answer a proposal at once. It accepts one of nothing but peace, and declines all others.
func (s *State) replyOf(tick kernel.Tick, minor, proposer world.NationID, number uint32, terms []diplomacy.Term) error {
	if len(terms) == 1 {
		if _, peace := terms[0].(*diplomacy.Peace); peace {
			return s.accept(tick, minor, proposer, number)
		}
	}
	return s.closeProposal(tick, minor, proposer, number)
}

// subsidize sets the subsidy of a nation for a minor one.
type subsidize struct {
	minor  string
	ducats int64
}

func decodeSubsidize(m *pb.SubsidizeMinorNation) (order, error) {
	if m.GetNation() == "" {
		return nil, errMissing
	}
	return subsidize{m.GetNation(), int64(m.GetDucats())}, nil
}

// owns gives the same answer for a nation that does not exist, one that the player does not know, and one with a seat.
func (o subsidize) owns(s *State, nation world.NationID) bool {
	id, ok := s.nationByKey(nation, o.minor)
	return ok && s.World.IsMinor(id)
}

func (o subsidize) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	minor, _ := s.nationByKey(nation, o.minor)
	if o.ducats > 0 && (s.bankrupt(nation) || s.Wars.AtWar(nation, minor)) {
		return kernel.NotAble, nil
	}
	switch err := s.Courts.SetSubsidy(nation, minor, o.ducats); {
	case errors.Is(err, diplomacy.ErrTerms):
		return kernel.Malformed, nil
	case err != nil:
		return kernel.NotAble, nil
	}
	return kernel.Accepted, nil
}
