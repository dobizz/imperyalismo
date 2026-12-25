package state

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const previewed = pb.PreviewResultCode_PREVIEW_RESULT_CODE_DONE

// wealth is what a nation has that a rule can change, as far as orders and money go.
type wealth struct {
	free            map[economy.Asset]kernel.Quantity
	workers, queued map[world.ProvinceID]int
	buildings       int
	offers          int
}

func wealthOf(s *State, nation world.NationID) wealth {
	w := &standingWorld{s: s}
	x := wealth{free: map[economy.Asset]kernel.Quantity{}, workers: map[world.ProvinceID]int{}, queued: map[world.ProvinceID]int{}}
	for asset, q := range s.Ledger.Balances(economy.NationAccount(nation)) {
		x.free[asset] = q
	}
	for _, c := range w.Committed(nation) {
		x.free[c.Asset] -= c.Amount
	}
	for p := range s.World.Provinces() {
		if p.Owner == nation {
			x.workers[p.ID] = w.Staff(nation, p.ID, economy.Artisans).Waiting + w.Staff(nation, p.ID, economy.Masters).Waiting
			x.queued[p.ID] = len(s.Military.Queue(p.ID))
			x.buildings += w.Backlog(nation, p.ID).Length
		}
	}
	x.offers = -w.FreeOffers(nation)
	return x
}

// compareEffects checks what a preview says against what changed in a match.
func compareEffects(t *testing.T, s *State, rules []*pb.RulePreview, before, after wealth) {
	t.Helper()
	workers, units := map[string]int{}, map[string]int{}
	buildings, offers, back, treaties := 0, 0, 0, 0
	costs := map[economy.Asset]kernel.Quantity{}
	for _, r := range rules {
		for _, e := range r.GetEffects() {
			workers[e.GetWorkers().GetProvince()] += int(e.GetWorkers().GetCount())
			units[e.GetUnits().GetProvince()] += int(e.GetUnits().GetCount())
			switch {
			case e.GetBuilding() != nil:
				buildings++
			case e.GetOffer() != nil:
				offers++
			case e.GetTakenBack() != nil:
				back++
			case e.GetProposal() != nil, e.GetCall() != nil:
				treaties++
			}
		}
		for _, c := range r.GetCosts() {
			asset := economy.Asset(c.GetGood())
			if asset == "" {
				asset = economy.Money
			}
			costs[asset] += kernel.Quantity(c.GetAmount())
		}
	}
	for id := range before.workers {
		p, _ := s.World.Province(id)
		if got := after.workers[id] - before.workers[id]; got != workers[p.Key] {
			t.Errorf("%s: %d workers were ordered, the preview says %d", p.Key, got, workers[p.Key])
		}
		if got := after.queued[id] - before.queued[id]; got != units[p.Key] {
			t.Errorf("%s: %d units were ordered, the preview says %d", p.Key, got, units[p.Key])
		}
	}
	if after.buildings-before.buildings != buildings || after.offers-before.offers != offers-back {
		t.Errorf("the preview says %d buildings, %d offers and %d taken back; before %+v, after %+v",
			buildings, offers, back, before, after)
	}
	if back > 0 || treaties > 0 { // Those can also bring something in.
		return
	}
	for asset, q := range before.free {
		if q-after.free[asset] != costs[asset] {
			t.Errorf("%s: %d were spent, the preview says %d", asset, q-after.free[asset], costs[asset])
		}
	}
}

// foretell compares a preview with what really happens in the next tick, in which all kinds of rules run. No other
// nation may have orders. It takes that tick, unless there is a draft, which is put only in a copy.
func foretell(t *testing.T, m *Match, seat kernel.Seat, request *pb.PreviewOrders) *pb.OrdersPreview {
	t.Helper()
	next := m.Tick() + 1
	if next%kernel.Tick(kernel.Economy) != 0 {
		t.Fatalf("no kind but falling back runs at tick %d", next)
	}
	nation, whole := nationAt(t, m, seat), hash(t, m)
	trial, ok, err := m.trial(seat, request)
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	copied, err := trial.run()
	if err != nil {
		t.Fatal(err)
	}
	said := trial.answer
	if said.GetCode() != previewed || said.GetTick() != uint32(m.Tick()) { //nolint:gosec // Small.
		t.Fatalf("the preview is %v", said)
	}
	if hash(t, m) != whole {
		t.Fatal("the preview changed the match")
	}

	really, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	if result, _, err := trial.put(really.State(), next, nation); err != nil || result != kernel.Accepted {
		t.Fatal(result, err)
	}
	before := wealthOf(really.State(), nation)
	if err := runStanding(really.State(), next, nil); err != nil {
		t.Fatal(err)
	}
	compareEffects(t, copied, said.GetRules(), before, wealthOf(really.State(), nation))
	want, wantErr := kernel.Encode(really.State())
	got, gotErr := kernel.Encode(copied)
	if wantErr != nil || gotErr != nil || !bytes.Equal(got, want) {
		t.Errorf("tick %d: the rules left the match in another state than the preview says: %v, %v", next, wantErr, gotErr)
	}
	rules := really.State().Standing.Rules(nation)
	if request.GetDraft() == nil && len(request.GetReserves()) == 0 {
		steps(t, m, next)
		rules = m.State().Standing.Rules(nation)
	}
	if len(rules) != len(said.GetRules()) {
		t.Fatalf("the preview has %d rules of %d", len(said.GetRules()), len(rules))
	}
	for i, r := range rules {
		p := said.GetRules()[i]
		outcome := pb.RuleOutcome(r.Outcome)
		if !r.On {
			outcome = 0
		}
		if p.GetOn() != r.On || p.GetOutcome() != outcome || p.GetRule() != r.Number && !p.GetDraft() {
			t.Errorf("tick %d: rule %+v, the preview says %v", next, r, p)
		}
	}
	return said
}

func beforeEconomyTick(t *testing.T, m *Match) {
	t.Helper()
	steps(t, m, (m.Tick()/300+1)*300-1)
}

func onRule(r *pb.PutRule) *pb.PutRule {
	r.On = true
	return r
}

// This is the check of task P7-05, for each kind of rule: what the preview says is what the next evaluation does.
func TestPreviewOfEachKind(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rule func(t *testing.T, m *Match) *pb.PutRule
		want func(e *pb.RuleEffect) bool
		cost string
	}{
		"train": {
			func(t *testing.T, m *Match) *pb.PutRule {
				return &pb.PutRule{Kind: &pb.PutRule_TrainWorkers{TrainWorkers: trainRule(capitalOf(t, m, nationAt(t, m, french)).Key, artisanLevel, 1000)}}
			}, func(e *pb.RuleEffect) bool {
				return e.GetWorkers().GetCount() > 0 && e.GetWorkers().GetLevel() == artisanLevel
			}, "",
		},
		"buy": {
			func(*testing.T, *Match) *pb.PutRule { return buyKind("horses", 4, 5000, 1000) },
			func(e *pb.RuleEffect) bool {
				return proto.Equal(e.GetOffer(), &pb.OfferPosted{Buy: true, Good: "horses", Quantity: 4000, Price: 5000})
			}, "",
		},
		"sell": {
			func(*testing.T, *Match) *pb.PutRule { return sellKind("wool", 3, 2000, 1) },
			func(e *pb.RuleEffect) bool {
				return proto.Equal(e.GetOffer(), &pb.OfferPosted{Good: "wool", Quantity: 3000, Price: 2000})
			}, "wool",
		},
		"build": {
			func(t *testing.T, m *Match) *pb.PutRule {
				return buildKind(capitalOf(t, m, nationAt(t, m, french)).Key, step("governor_seat", "", 1), step("fort", "", 1), step("sawmill", "", 3))
			}, func(e *pb.RuleEffect) bool { return e.GetBuilding().GetBuilding() != "" }, "",
		},
		"recruit": {
			func(t *testing.T, m *Match) *pb.PutRule {
				return recruitKind(capitalOf(t, m, nationAt(t, m, french)).Key, "pikemen", 2)
			}, func(e *pb.RuleEffect) bool {
				return e.GetUnits().GetCount() == 2 && e.GetUnits().GetUnit() == "pikemen"
			}, "",
		},
		"stance": {
			func(*testing.T, *Match) *pb.PutRule { return stanceKind(landScope(), pb.Stance_STANCE_HOLD) },
			func(e *pb.RuleEffect) bool {
				return proto.Equal(e.GetStance(), &pb.StanceGiven{Stance: pb.Stance_STANCE_HOLD, Units: 3})
			}, "none",
		},
		"accept a proposal": {
			func(*testing.T, *Match) *pb.PutRule { return proposalsKind("", accepts, -200, embassyKind) },
			func(e *pb.RuleEffect) bool {
				return e.GetProposal().GetNation() == "venice" && e.GetProposal().GetAccepted() && e.GetProposal().GetNumber() == 1
			}, "none",
		},
		"decline a proposal": {
			func(*testing.T, *Match) *pb.PutRule { return proposalsKind("venice", refuses, 200) },
			func(e *pb.RuleEffect) bool { return e.GetProposal() != nil && !e.GetProposal().GetAccepted() }, "none",
		},
		"join a war": {
			func(*testing.T, *Match) *pb.PutRule { return callsKind("", accepts, -200, false) },
			func(e *pb.RuleEffect) bool {
				return proto.Equal(e.GetCall(), &pb.CallAnswered{Caller: "portugal", Enemy: "england", Joined: true})
			}, "none",
		},
		"refuse a call": {
			func(*testing.T, *Match) *pb.PutRule { return callsKind("portugal", refuses, 200, true) },
			func(e *pb.RuleEffect) bool { return e.GetCall() != nil && !e.GetCall().GetJoined() }, "none",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t)
			france := nationAt(t, m, french)
			for good := range m.State().World.Content().Goods.All() {
				give(t, m, france, economy.Asset(good), 50_000)
			}
			addUnits(t, m, france, "pikemen", townAt(t, m, capitalOf(t, m, france).ID), 3)
			reattach(t, m)
			sign(t, m, french, portuguese, pactTerm(diplomacy.PactAlliance))
			must(t, m, venetian, proposeTo("france", embassyTerm(24)))
			must(t, m, english, warCommand("portugal"))
			beforeEconomyTick(t, m)
			rule := onRule(c.rule(t, m))
			if name == "recruit" {
				rule.GetRecruit().Count += 3 // On top of those that are there.
			}
			said := foretell(t, m, french, &pb.PreviewOrders{Nonce: 7, Draft: rule})
			got := said.GetRules()[0]
			if said.GetNonce() != 7 || !got.GetDraft() || got.GetRule() != 0 || got.GetOutcome() != done ||
				len(got.GetEffects()) != 1 || !c.want(got.GetEffects()[0]) {
				t.Errorf("the preview is %v", said)
			}
			if (len(got.GetCosts()) == 0) != (c.cost == "none") || c.cost == "wool" && got.GetCosts()[0].GetGood() != "wool" {
				t.Errorf("it costs %v", got.GetCosts())
			}
			// The same once more, with the rule in the match.
			if r := m.State().Standing.Put(france, 0, true, ruleIn(t, m, rule)); r != kernel.Accepted {
				t.Fatal(r)
			}
			again := foretell(t, m, french, &pb.PreviewOrders{})
			if x := again.GetRules()[0]; x.GetDraft() || !slices.EqualFunc(x.GetEffects(), got.GetEffects(), func(a, b *pb.RuleEffect) bool { return proto.Equal(a, b) }) {
				t.Errorf("without a draft it is %v", x)
			}
		})
	}
}

// ruleIn returns the rule that a message means in a match.
func ruleIn(t *testing.T, m *Match, r *pb.PutRule) orders.Rule {
	t.Helper()
	o, err := decodePutRule(r)
	if err != nil {
		t.Fatal(err)
	}
	put, _ := o.(putRule)
	made, ok := put.rule(m.State())
	if !ok {
		t.Fatalf("no such rule: %v", r)
	}
	return made
}

// The army was hit, and the preview says how many units leave.
func TestPreviewOfFallingBack(t *testing.T) {
	t.Parallel()
	r := newRetreat(t, nil)
	enemies, own := unitIDs(t, r.Match, 1, "france"), unitIDs(t, r.Match, 1, "england")
	sendAll(t, r.Match, 1, attackCommand(enemies[0], own...))
	hit := func() bool {
		return (r.Tick()+1)%300 == 0 && len((&standingWorld{s: r.State()}).Struck(r.france)) > 0
	}
	r.until("the army is hit", hit)
	never := foretell(t, r.Match, 2, &pb.PreviewOrders{Draft: onRule(fallBackKind(landScope(), 0))})
	if got := never.GetRules()[0]; got.GetOutcome() != nothingToDo || got.GetEffects() != nil {
		t.Errorf("at 0 percent it is %v", got)
	}
	for _, id := range r.army { // Weak enough, whatever the luck was.
		if u, ok := r.State().World.Unit(id); ok {
			if err := r.State().World.SetStrength(id, max(1, u.FullStrength/4)); err != nil {
				t.Fatal(err)
			}
		}
	}
	left := uint32(len((&standingWorld{s: r.State()}).Struck(r.france))) //nolint:gosec // At most 5.
	said := foretell(t, r.Match, 2, &pb.PreviewOrders{Draft: onRule(fallBackKind(landScope(), 90))})
	got := said.GetRules()[0]
	if got.GetOutcome() != done || len(got.GetEffects()) != 1 || got.GetEffects()[0].GetFallBack().GetUnits() != left || left == 0 {
		t.Errorf("%d units were hit, and the preview is %v", left, got)
	}
	// Put for real, it does the same.
	r.State().Standing.Put(r.france, 0, true, ruleIn(t, r.Match, fallBackKind(landScope(), 90)))
	foretell(t, r.Match, 2, &pb.PreviewOrders{})
	if !r.leaves() {
		t.Error("the army stays")
	}
}

// This is the check of task P7-05 for lists of rules: whatever they are, and however the nation stands, the preview
// that is taken right before a run is what the run does. All that a rule can meet comes up: reserves, want, war,
// proposals and calls, and rules that are off, changed and out of order.
func TestPreviewEqualsTheNextRun(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		t.Run(string(rune('a'+seed)), func(t *testing.T) { //nolint:gosec // Below 4.
			t.Parallel()
			seen := randomPreviews(t, rand.New(rand.NewPCG(seed, 75)), 14) //nolint:gosec // A repeatable test.
			t.Log(seen)
			if len(seen) < 8 {
				t.Errorf("only %d kinds of effects and outcomes came up: %v", len(seen), seen)
			}
		})
	}
}

func randomPreviews(t *testing.T, rng *rand.Rand, rounds int) map[string]int {
	t.Helper()
	m, seen := concert(t), map[string]int{}
	s, france, england := m.State(), nationAt(t, m, french), nationAt(t, m, english)
	home := capitalOf(t, m, france)
	town := townAt(t, m, home.ID)
	beside := (&retreat{T: t, Match: m}).beside(town)
	var land []string
	for p := range s.World.Provinces() {
		if p.Owner == france {
			land = append(land, p.Key)
		}
	}
	goods := []string{"horses", "arms", "lumber", "grain", "tools", "paper"}
	pick := func(list []string) string { return list[rng.IntN(len(list))] }
	province := func() string {
		if rng.IntN(3) == 0 {
			return pick(land)
		}
		return home.Key
	}
	scope := func() *pb.UnitScope {
		return []*pb.UnitScope{landScope(), seaScope(), provinceScope(home.Key), provinceScope(province())}[rng.IntN(4)]
	}
	answer := func() pb.RuleAnswer { return pb.RuleAnswer(1 + rng.Int32N(3)) }
	nation := func() string { return pick([]string{"", "", "venice", "england", "portugal"}) }
	random := func() *pb.PutRule {
		switch rng.IntN(9) {
		case 0:
			return &pb.PutRule{Kind: &pb.PutRule_TrainWorkers{TrainWorkers: trainRule(province(), pb.WorkerLevel(1+rng.Int32N(2)), 1+rng.Uint32N(400))}}
		case 1:
			return buyKind(pick(goods), 1+rng.Int64N(9), 1+rng.Int64N(9000), 1+rng.Int64N(90))
		case 2:
			return sellKind(pick(goods), 1+rng.Int64N(9), 1+rng.Int64N(9000), rng.Int64N(60))
		case 3:
			return buildKind(province(), step("fort", "", 1), step("governor_seat", "", 1), step("sawmill", "", 1+rng.Uint32N(3)))
		case 4:
			if rng.IntN(2) == 0 {
				return bordersKind("pikemen", 1+rng.Uint32N(3))
			}
			return recruitKind(province(), pick([]string{"pikemen", "archers", "galleys"}), 1+rng.Uint32N(12))
		case 5:
			return stanceKind(scope(), pb.Stance(1+rng.Int32N(3)))
		case 6:
			return fallBackKind(scope(), rng.Uint32N(91))
		case 7:
			var terms []pb.TreatyTermKind
			for kind := pb.TreatyTermKind(1); kind <= 6; kind++ {
				if rng.IntN(2) == 0 {
					terms = append(terms, kind)
				}
			}
			return proposalsKind(nation(), answer(), rng.Int32N(120)-60, terms...)
		}
		return callsKind(nation(), answer(), rng.Int32N(120)-60, rng.IntN(2) == 0)
	}
	declare(t, m, english, french)
	for _, partner := range []kernel.Seat{portuguese, danish} {
		sign(t, m, french, partner, pactTerm(diplomacy.PactAlliance))
	}
	var numbers []uint32
	for range rounds {
		for _, good := range goods {
			give(t, m, france, economy.Asset(good), kernel.Quantity(1+rng.IntN(60_000)))
		}
		setMoney(t, m, france, kernel.Quantity(1+rng.IntN(3_000_000)))
		addUnits(t, m, france, pick([]string{"pikemen", "archers"}), town, 1+rng.IntN(3))
		addUnits(t, m, england, "pikemen", beside, 1+rng.IntN(3))
		reattach(t, m)
		if own := unitIDs(t, m, english, "england"); len(own) > 0 {
			if enemies := unitIDs(t, m, english, "france"); len(enemies) > 0 {
				send(t, m, english, attackCommand(enemies[rng.IntN(len(enemies))], own[len(own)-1]))
			}
		}
		for _, other := range []kernel.Seat{venetian, austrian} {
			terms := [][]*pb.TreatyTerm{
				{embassyTerm(24)},
				{embassyTerm(24), pactTerm(diplomacy.PactNonAggression)},
				{pactTerm(diplomacy.PactDefensive)},
				{embassyTerm(24), tradeTerm(24)},
				{pactTerm(diplomacy.PactAlliance)},
			}
			send(t, m, other, proposeTo("france", terms[rng.IntN(len(terms))]...))
		}
		send(t, m, []kernel.Seat{venetian, austrian}[rng.IntN(2)], warCommand(pick([]string{"portugal", "denmark"})))
		beforeEconomyTick(t, m)

		// Only now, so that no rule that falls back has run before.
		for _, asset := range append([]string{string(economy.Money)}, goods...) {
			s.Standing.SetReserve(france, economy.Asset(asset), kernel.Quantity(rng.Int64N(2)*rng.Int64N(400_000)))
		}
		for range 5 {
			number := uint32(0)
			if len(numbers) > 6 || len(numbers) > 0 && rng.IntN(3) == 0 {
				number = numbers[rng.IntN(len(numbers))]
			}
			if s.Standing.Put(france, number, rng.IntN(5) > 0, ruleIn(t, m, random())) != kernel.Accepted {
				t.Fatal("a rule was refused")
			}
			if number == 0 {
				rules := s.Standing.Rules(france)
				numbers = append(numbers, rules[len(rules)-1].Number)
			}
			s.Standing.Move(france, numbers[rng.IntN(len(numbers))], rng.IntN(len(numbers)))
		}
		position := rng.Uint32N(8)
		foretell(t, m, french, &pb.PreviewOrders{
			Draft: onRule(random()), Position: &position,
			Reserves: []*pb.SetReserve{{Amount: rng.Int64N(900_000)}, {Good: "arms", Amount: rng.Int64N(20_000)}},
		})
		for _, r := range foretell(t, m, french, &pb.PreviewOrders{}).GetRules() {
			seen[r.GetOutcome().String()]++
			for _, e := range r.GetEffects() {
				seen[strings.SplitN(e.String(), ":", 2)[0]]++
			}
		}
		if t.Failed() {
			t.FailNow()
		}
	}
	return seen
}

// Commands that arrive in the tick of the run do what the preview of the same draft says, and the draft counts for the
// rules after it.
func TestPreviewOfADraft(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	mustAccept(t, m, 1, turnedOff(putCommand(0, sellKind("wool", 5, 2000, 0))), putCommand(0, buyKind("grain", 20, 1000, 90_000)))
	steps(t, m, 300-kernel.MinDelay)
	setMoney(t, m, england, 100_000)
	first := uint32(0)
	draft := onRule(buyKind("horses", 10, 1000, 500))
	reserves := []*pb.SetReserve{{Amount: 80_000}, {Good: "wool", Amount: 5}}
	for i, c := range []*pb.Command{
		{Intention: &pb.Command_SetReserve{SetReserve: reserves[0]}},
		{Intention: &pb.Command_SetReserve{SetReserve: reserves[1]}},
		{Intention: &pb.Command_PutRule{PutRule: draft}},
		moveRuleCommand(3, 0),
	} {
		payload, err := proto.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Submit(1, kernel.CommandID{77, byte(i)}, payload); err != nil { //nolint:gosec // Below 4.
			t.Fatal(err)
		}
	}
	steps(t, m, 299)
	said := foretell(t, m, 1, &pb.PreviewOrders{Draft: draft, Position: &first, Reserves: reserves})
	if len(standingOf(t, m, 1).GetRules()) != 2 {
		t.Fatal("the commands ran too early")
	}
	steps(t, m, 300)
	var got []pb.RuleOutcome
	for _, r := range said.GetRules() {
		got = append(got, r.GetOutcome())
	}
	want := []pb.RuleOutcome{done, 0, done}
	if went := outcomes(t, m, 1); !slices.Equal(got, want) || !slices.Equal(went, want) {
		t.Errorf("the preview is %v, and it went %v", said, went)
	}
	// The draft leaves 10 of the 20 ducats above the reserve, though the rule after it wants 20.
	if q := said.GetRules()[2].GetEffects()[0].GetOffer().GetQuantity(); q != 10_000 {
		t.Errorf("it buys %d", q)
	}

	// A rule that is changed keeps its number and its place, and takes the old offer back, also when it is off.
	steps(t, m, 599)
	changed := buyKind("grain", 1, 900, 90_000)
	changed.Rule = 2
	for _, on := range []bool{true, false} {
		changed.On = on
		r := foretell(t, m, 1, &pb.PreviewOrders{Draft: changed}).GetRules()[2]
		if r.GetRule() != 2 || !r.GetDraft() || r.GetOn() != on || r.GetEffects()[0].GetTakenBack() == nil || (len(r.GetEffects()) == 2) != on {
			t.Errorf("on is %v: %v", on, r)
		}
	}
}

// A draft is refused like its command, and what is hidden gives the same answer as what does not exist.
func TestPreviewRefuses(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	foreign := capitalOf(t, m, nationAt(t, m, 2)).Key
	place, numbered := uint32(0), buyKind("wool", 1, 1000, 1)
	numbered.Rule = 9
	malformed, invalid := pb.PreviewResultCode_PREVIEW_RESULT_CODE_MALFORMED, pb.PreviewResultCode_PREVIEW_RESULT_CODE_INVALID_TARGET
	preview := func(seat kernel.Seat, request *pb.PreviewOrders) *pb.OrdersPreview {
		run, ok, err := m.PreviewOrders(seat, request)
		if err != nil || !ok {
			t.Fatal(err, ok)
		}
		said, err := run()
		if err != nil {
			t.Fatal(err)
		}
		return said
	}
	for name, c := range map[string]struct {
		request *pb.PreviewOrders
		want    pb.PreviewResultCode
	}{
		"no kind":             {&pb.PreviewOrders{Draft: &pb.PutRule{}}, malformed},
		"a place for nobody":  {&pb.PreviewOrders{Position: &place}, malformed},
		"too much":            {&pb.PreviewOrders{Reserves: []*pb.SetReserve{{Amount: -1}}}, malformed},
		"one good twice":      {&pb.PreviewOrders{Reserves: []*pb.SetReserve{{Amount: 1}, {Amount: 2}}}, malformed},
		"no such good":        {&pb.PreviewOrders{Reserves: []*pb.SetReserve{{Good: "mithril", Amount: 1}}}, malformed},
		"no such good to buy": {&pb.PreviewOrders{Draft: buyKind("mithril", 1, 1000, 1)}, malformed},
		"no such rule":        {&pb.PreviewOrders{Draft: numbered}, invalid},
		"no such province":    {&pb.PreviewOrders{Draft: recruitKind("atlantis", "pikemen", 1)}, invalid},
		"a foreign province":  {&pb.PreviewOrders{Draft: recruitKind(foreign, "pikemen", 1)}, invalid},
		"no such nation":      {&pb.PreviewOrders{Draft: callsKind("atlantis", accepts, 0, false)}, invalid},
		"oneself":             {&pb.PreviewOrders{Draft: callsKind("england", accepts, 0, false)}, invalid},
	} {
		c.request.Nonce = 3
		want := &pb.OrdersPreview{Nonce: 3, Code: c.want}
		if said := preview(1, c.request); !proto.Equal(said, want) {
			t.Errorf("%s: %v", name, said)
		}
	}
	for range 50 {
		if m.State().Standing.Put(nationAt(t, m, 1), 0, false, ruleIn(t, m, buyKind("wool", 1, 1000, 1))) != kernel.Accepted {
			t.Fatal("the list is full too early")
		}
	}
	if said := preview(1, &pb.PreviewOrders{Draft: buyKind("wool", 1, 1000, 1)}); said.GetCode() != pb.PreviewResultCode_PREVIEW_RESULT_CODE_NOT_ABLE {
		t.Errorf("a full list gives %v", said)
	}
	if said := preview(1, &pb.PreviewOrders{}); len(said.GetRules()) != 50 || said.GetRules()[0].GetOutcome() != 0 {
		t.Errorf("50 rules that are off give %v", said)
	}
	if run, ok, err := m.PreviewOrders(16, &pb.PreviewOrders{}); run != nil || ok || err != nil {
		t.Errorf("a seat without a nation gives %v, %v", ok, err)
	}
}

// What goes wrong in a copy is an error of the preview and leaves the match alone.
func TestPreviewFails(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 2)
	before := hash(t, m)
	whole, _, err := m.trial(1, &pb.PreviewOrders{})
	if err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(x *trial){
		"the state":   func(x *trial) { x.data = x.data[:len(x.data)/2] },
		"the memory":  func(x *trial) { x.memory = x.memory[:len(x.memory)/2] },
		"the content": func(x *trial) { x.set = eventContent(t, "war_declared") },
		"no vision":   func(x *trial) { x.set = &content.Set{} },
	} {
		x := whole
		spoil(&x)
		if _, err := x.run(); err == nil {
			t.Errorf("without %s there is a preview", name)
		}
	}
	if hash(t, m) != before {
		t.Error("the match has changed")
	}
}
