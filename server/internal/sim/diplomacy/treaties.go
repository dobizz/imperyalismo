package diplomacy

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// These errors say that a nation asked for something that cannot be done. Nothing has changed then. None
// of them depends on anything that the nation may not know: see [Treaties].
var (
	// ErrTerms reports terms that make no sense in any match with this content.
	ErrTerms = errors.New("invalid terms")
	// ErrNoTreaty reports a treaty that does not exist, or in which the nation cannot do this.
	ErrNoTreaty = errors.New("no such treaty")
	// ErrLimit reports a nation with too many open proposals, or a pair with too many treaties.
	ErrLimit = errors.New("too many treaties")
	// ErrCannotPay reports a nation that lacks what it would have to give itself.
	ErrCannotPay = errors.New("the nation cannot pay")
	// ErrCredit reports a nation in default that would promise money or borrow. It never speaks of the other nation.
	ErrCredit = errors.New("the nation has not paid a loan in default")
	// ErrKnowledge reports a technology whose year has not come, that the nation would have to give but does
	// not know, or that it would get but knows or cannot use yet. It never speaks of the other nation.
	ErrKnowledge = errors.New("the nation cannot give or learn the technology")
	// ErrEmbassy reports an agreement between two nations without the embassy that it needs.
	ErrEmbassy = errors.New("the two nations have no embassy")
	// ErrDuplicate reports an embassy, a trade agreement or a pact between two nations that have one, or a closer
	// pact.
	ErrDuplicate = errors.New("the two nations have this agreement")
)

// ErrTreaties reports treaties that do not fit the rest of the state.
var ErrTreaties = errors.New("invalid treaties")

// firstEscrow is the number of the escrow account before that of the first treaty. Treaties have the upper
// half of the numbers, so that they never share an account with an offer or a building.
const firstEscrow = 1 << 31

// Treaty is a bundle of terms between two nations: a proposal until the recipient accepts it, and then in
// force until all terms are fulfilled or one side breaks it.
type Treaty struct {
	id uint32 // Across the match, so it is secret. The escrow account is made from it.
	// Number identifies the treaty between its two nations. It counts only their own, so it tells them
	// nothing about others, and it is never used again.
	Number              uint32
	Proposer, Recipient world.NationID
	// Signed is false for a proposal.
	Signed bool
	// Since is the tick of the proposal or, if signed, of the signature.
	Since   kernel.Tick
	Clauses []Clause
}

// Clause is a term of a treaty and whether it is fulfilled.
type Clause struct {
	Term Term
	Done bool
}

// Side returns the side of a nation, or 0 if it has no part in the treaty.
func (t *Treaty) Side(n world.NationID) Side {
	switch n {
	case t.Proposer:
		return Proposer
	case t.Recipient:
		return Recipient
	}
	return noSide
}

// nation returns the nation on a side, which must be valid.
func (t *Treaty) nation(side Side) world.NationID {
	if side == Proposer {
		return t.Proposer
	}
	return t.Recipient
}

func (t *Treaty) parties() *parties {
	return &parties{t.Proposer, t.Recipient, economy.EscrowAccount(firstEscrow + t.id)}
}

// open collects transfers of the clauses that are not fulfilled. Once signed, what is paid in instalments holds
// nothing.
func (t *Treaty) open(transfers func(Term) []economy.Transfer) []economy.Transfer {
	var list []economy.Transfer
	for _, c := range t.Clauses {
		if _, paidLater := c.Term.(scheduled); !c.Done && (!paidLater || !t.Signed) {
			list = append(list, transfers(c.Term)...)
		}
	}
	return list
}

func (t *Treaty) hold(side Side) []economy.Transfer {
	return t.open(func(term Term) []economy.Transfer { return term.hold(t.parties(), side) })
}

func (t *Treaty) giveBack(side Side) []economy.Transfer {
	return t.open(func(term Term) []economy.Transfer { return term.giveBack(t.parties(), side) })
}

// treatyRules is what the content says about treaties. It never changes.
type treatyRules struct {
	assets       []economy.Asset
	techs        []content.TechRef // In ascending order.
	proposal     kernel.Tick       // How long a proposal stays open.
	kept         kernel.Tick       // How long an obligation must last to earn trust.
	paymentHours int64             // The longest delay of a payment.
	proposals    int               // The most open proposals of a nation.
	perPair      int               // The most treaties in force between two nations.
	terms        int               // The most terms in a treaty.
	shortest     int64             // The fewest hours that an agreement lasts.
	longest      int64             // And the most.
	notice       kernel.Tick       // How long before a war a nation with a pact gives notice.
	tribute      int64             // The highest tribute of a vassal, in percent.
	annexation   kernel.Tick       // How long a nation must be a vassal before it can be annexed.

	// Of subsidies and loans.
	interval, instalments, scheduleHours int64 // The most hours between two, instalments, and hours in all.
	repaymentPercent                     int64 // The most that a loan asks back, of what it lends.
	loans                                int   // The most loans that a nation can owe.
	late                                 kernel.Tick
	trustEvery                           kernel.Tick
}

// Treaties holds the proposals and treaties of a match. Create it with [NewTreaties]. It is not safe for
// concurrent use.
//
// Whatever a nation gives is set aside as soon as it agrees: the proposer pays into escrow with the
// proposal, and the recipient with the acceptance. An acceptance can therefore fail only because the
// recipient cannot pay, and only the recipient learns of it. The proposer cannot tell it from silence, so
// asking for goods does not reveal whether the other nation has them. In the same way only the recipient
// learns that it cannot give or learn a technology.
type Treaties struct {
	rules     treatyRules
	knowledge Knowledge // See Teach.
	last      uint32    // The newest id.
	list      []Treaty  // By id.
	// numbers holds the last Number of each pair that ever had a proposal, by pair. It must outlive the
	// treaties: if a number came back, an acceptance on its way could sign other terms.
	numbers []pairNumber
	// reports holds the figures that embassies show, by pair. See Observe.
	reports []embassyReport
	// contracts are the subsidies and loans of signed treaties, by treaty id and term. See loan.go.
	contracts []contract
	trusted   []trusted    // By nation.
	bank      Bank         // See UseBank.
	wars      Belligerents // See UseWars.
	realm     Realm        // See UseRealm.
	partings  []parting    // By breaker and other. See pacts.go.
	pacts     pactTable    // Follows from the list.
	revision  uint64       // See Revision.
	drafts    uint64       // Counts the proposals that were made, and what was removed. See PaperRevision.
}

type pairNumber struct {
	low, high world.NationID
	last      uint32
}

func (p pairNumber) compare(q pairNumber) int {
	return cmp.Or(cmp.Compare(p.low, q.low), cmp.Compare(p.high, q.high))
}

// NewTreaties returns no treaties, with the rules in the balance numbers of the content.
func NewTreaties(set *content.Set) (*Treaties, error) {
	r := reader{set: set}
	positive := func(key string, highest int64) int64 {
		known := len(r.problems)
		n := r.number(key)
		if len(r.problems) == known && (n < 1 || n > highest) {
			r.problems = append(r.problems, fmt.Errorf("%w: %s must be from 1 to %d", ErrBalance, key, highest))
		}
		return n
	}
	const (
		mostHours = 100_000 // Far longer than a match.
		mostItems = 100     // Keeps the state small.
	)
	t := &Treaties{knowledge: noKnowledge{}, bank: noBank{}, wars: noWar{}, realm: noRealm{}, rules: treatyRules{
		assets:       economy.NewLedger(set).Assets(),
		proposal:     hours(positive("treaty_proposal_hours", mostHours)),
		kept:         hours(positive("treaty_kept_hours", mostHours)),
		paymentHours: positive("treaty_payment_hours_maximum", mostHours),
		proposals:    int(positive("treaty_proposals_maximum", mostItems)),
		perPair:      int(positive("treaty_pair_maximum", mostItems)),
		terms:        int(positive("treaty_terms_maximum", mostItems)),
		shortest:     positive("treaty_agreement_hours_minimum", mostHours),
		longest:      positive("treaty_agreement_hours_maximum", mostHours),
		notice:       hours(positive("war_notice_hours", mostHours)),
		tribute:      positive("vassal_tribute_percent_maximum", 100),
		annexation:   hours(positive("vassal_annexation_hours", mostHours)),

		interval:         positive("treaty_schedule_interval_hours_maximum", mostHours),
		instalments:      positive("treaty_schedule_instalments_maximum", mostItems),
		scheduleHours:    positive("treaty_schedule_hours_maximum", mostHours),
		repaymentPercent: positive("treaty_loan_repayment_percent_maximum", 1000),
		loans:            int(positive("treaty_loans_maximum", mostItems)),
		late:             hours(positive("treaty_late_hours", mostHours)),
		trustEvery:       hours(positive("treaty_contract_trust_hours", mostHours)),
	}}
	if len(r.problems) == 0 && t.rules.shortest > t.rules.longest {
		r.problems = append(r.problems, fmt.Errorf("%w: treaty_agreement_hours_maximum is below the minimum", ErrBalance))
	}
	for key := range set.Techs.All() {
		t.rules.techs = append(t.rules.techs, content.TechRef(key))
	}
	return t, errors.Join(r.problems...)
}

// Teach sets what the nations know. Until then no treaty can hold a technology.
func (t *Treaties) Teach(k Knowledge) { t.knowledge = k }

// InForce returns the two nations of each treaty that is signed and not yet fulfilled.
func (t *Treaties) InForce() iter.Seq2[world.NationID, world.NationID] {
	return func(yield func(a, b world.NationID) bool) {
		for _, treaty := range t.list {
			if treaty.Signed && !yield(treaty.Proposer, treaty.Recipient) {
				return
			}
		}
	}
}

// Revision changes whenever what the agreements in force mean for others does, the figures of an embassy, or
// a subsidy or loan.
// It is not part of the state.
func (t *Treaties) Revision() uint64 { return t.revision }

// inForce reports whether the treaty is signed and has a clause of a kind that is not done.
func (t *Treaty) inForce(kind termKind) bool {
	return t.Signed && slices.ContainsFunc(t.Clauses, func(c Clause) bool { return !c.Done && c.Term.kind() == kind })
}

// Partners returns a bit for each nation that a nation has an embassy, a trade agreement or a pact with. How many of these
// the two have makes no difference.
func (t *Treaties) Partners(nation world.NationID) uint64 {
	var partners uint64
	for _, treaty := range t.list {
		side := treaty.Side(nation)
		if side == noSide {
			continue
		}
		if _, level := treaty.pact(); level != NoPact || treaty.inForce(kindEmbassy) || treaty.inForce(kindTrade) {
			partners |= 1 << treaty.nation(side.Opposite())
		}
	}
	return partners
}

// SetAside calls visit with all that nations have set aside in proposals and treaties, and would get back if these came to
// nothing.
func (t *Treaties) SetAside(visit func(world.NationID, economy.Asset, kernel.Quantity)) {
	for _, treaty := range t.list {
		sides := []Side{Proposer}
		if treaty.Signed {
			sides = []Side{Proposer, Recipient}
		}
		for _, side := range sides {
			for _, back := range treaty.giveBack(side) {
				visit(treaty.nation(side), back.Asset, back.Amount)
			}
		}
	}
}

// Debts calls visit with what each nation still has to pay back on each of its loans.
func (t *Treaties) Debts(visit func(debtor world.NationID, left kernel.Quantity)) {
	for _, k := range t.contracts {
		treaty, term := t.term(k)
		if _, loan := term.(*Loan); loan && k.left(term) > 0 {
			visit(treaty.nation(term.debtor()), k.left(term))
		}
	}
}

// between reports whether two nations have a treaty in force with a term of a kind.
func (t *Treaties) between(a, b world.NationID, kind termKind) bool {
	return a != b && slices.ContainsFunc(t.list, func(treaty Treaty) bool {
		return treaty.Side(a) != noSide && treaty.Side(b) != noSide && treaty.inForce(kind)
	})
}

// Embassy reports whether two nations have an embassy. Both know it.
func (t *Treaties) Embassy(a, b world.NationID) bool { return t.between(a, b, kindEmbassy) }

// TradeAgreed reports whether two nations have a trade agreement.
func (t *Treaties) TradeAgreed(a, b world.NationID) bool { return t.between(a, b, kindTrade) }

// Bound reports whether a treaty makes a nation close its trade with a target.
func (t *Treaties) Bound(nation, target world.NationID) bool {
	for i := range t.list { // It is asked for each offer on the market, so nothing is copied.
		treaty := &t.list[i]
		side := treaty.Side(nation)
		if side == noSide || !treaty.Signed {
			continue
		}
		for j := range treaty.Clauses {
			c := &treaty.Clauses[j]
			if term, ok := c.Term.(*Embargo); ok && !c.Done && term.Target == target && term.binds(side) {
				return true
			}
		}
	}
	return false
}

// permitted checks what a treaty needs of the two together, which both know: no second embassy or trade
// agreement, no pact that is included in one that they have, an embassy for the agreements that need one,
// and what is public about vassals.
func (t *Treaties) permitted(tick kernel.Tick, treaty *Treaty) error {
	// Between two nations at war only a treaty with peace in it makes sense, and only between them does peace.
	switch war := t.wars.AtWar(treaty.Proposer, treaty.Recipient); {
	case war && !treaty.makesPeace():
		return ErrAtWar
	case !war && treaty.makesPeace():
		return ErrAtPeace
	}
	embassy := t.Embassy(treaty.Proposer, treaty.Recipient)
	offered, needed := false, false
	for _, c := range treaty.Clauses {
		switch term := c.Term.(type) {
		case *Embassy:
			if embassy {
				return ErrDuplicate
			}
			offered = true
		case *Trade:
			if t.TradeAgreed(treaty.Proposer, treaty.Recipient) {
				return ErrDuplicate
			}
			needed = true
		case *Embargo:
			needed = true
		case *Pact:
			if term.Level <= t.Pact(treaty.Proposer, treaty.Recipient) {
				return ErrDuplicate
			}
			if term.Level >= PactDefensive && (t.Overlord(treaty.Proposer) != 0 || t.Overlord(treaty.Recipient) != 0) {
				return ErrVassal
			}
		case *Vassalage:
			if err := t.mayRule(treaty.nation(term.Vassal), treaty.nation(term.Vassal.Opposite())); err != nil {
				return err
			}
		case *Annexation:
			if err := t.mayAnnex(tick, treaty.nation(term.Vassal), treaty.nation(term.Vassal.Opposite())); err != nil {
				return err
			}
		}
	}
	if needed && !embassy && !offered {
		return ErrEmbassy
	}
	return nil
}

// Of returns the proposals and treaties of a nation, oldest first. The caller must not modify the clauses.
func (t *Treaties) Of(nation world.NationID) []Treaty {
	var list []Treaty
	for _, treaty := range t.list {
		if treaty.Side(nation) != noSide {
			list = append(list, treaty)
		}
	}
	return list
}

// OpenTo returns the proposals to a nation that it can still answer at a tick: the one that lapses first comes first,
// and then they go by proposer and number. The caller must not modify the clauses.
func (t *Treaties) OpenTo(tick kernel.Tick, nation world.NationID) []Treaty {
	var list []Treaty
	for _, treaty := range t.list {
		if !treaty.Signed && treaty.Recipient == nation && !t.expired(treaty, tick) {
			list = append(list, treaty)
		}
	}
	slices.SortFunc(list, func(a, b Treaty) int { // All stay open for the same time.
		return cmp.Or(cmp.Compare(a.Since, b.Since), cmp.Compare(a.Proposer, b.Proposer), cmp.Compare(a.Number, b.Number))
	})
	return list
}

// Get returns the treaty with a number between two nations, in either order, and whether it exists.
func (t *Treaties) Get(a, b world.NationID, number uint32) (Treaty, bool) {
	i := t.find(a, b, number)
	if i < 0 {
		return Treaty{}, false
	}
	return t.list[i], true
}

func (t *Treaties) find(a, b world.NationID, number uint32) int {
	return slices.IndexFunc(t.list, func(treaty Treaty) bool {
		return treaty.Number == number && a != b && treaty.Side(a) != noSide && treaty.Side(b) != noSide
	})
}

// proposal returns the position of a proposal that is still open, or ErrNoTreaty.
func (t *Treaties) proposal(tick kernel.Tick, a, b world.NationID, number uint32) (int, error) {
	i := t.find(a, b, number)
	if i < 0 || t.list[i].Signed || t.expired(t.list[i], tick) {
		return 0, ErrNoTreaty
	}
	return i, nil
}

func (t *Treaties) expired(treaty Treaty, tick kernel.Tick) bool {
	return !treaty.Signed && tick-treaty.Since >= t.rules.proposal
}

// Propose offers terms to another nation and sets aside what the proposer would give. It returns the
// number of the proposal. Whether the recipient could pay is not checked, because the proposer must not
// learn it.
func (t *Treaties) Propose(
	tick kernel.Tick, ledger *economy.Ledger, proposer, recipient world.NationID, terms []Term,
) (uint32, error) {
	return t.propose(tick, ledger, proposer, recipient, terms, nil)
}

// Counter answers an open proposal with other terms. The sides change: the nation that counters is the
// proposer now. The first proposal ends, unless the new one is refused.
func (t *Treaties) Counter(
	tick kernel.Tick, ledger *economy.Ledger, nation, other world.NationID, number uint32, terms []Term,
) (uint32, error) {
	i, err := t.proposal(tick, nation, other, number)
	if err != nil || t.list[i].Side(nation) != Recipient {
		return 0, ErrNoTreaty
	}
	return t.propose(tick, ledger, nation, other, terms, &t.list[i])
}

func (t *Treaties) propose(
	tick kernel.Tick, ledger *economy.Ledger, proposer, recipient world.NationID, terms []Term, answered *Treaty,
) (uint32, error) {
	treaty := Treaty{Proposer: proposer, Recipient: recipient, Since: tick}
	for _, term := range terms {
		treaty.Clauses = append(treaty.Clauses, Clause{Term: term})
	}
	if proposer == recipient || proposer == 0 || recipient == 0 {
		return 0, fmt.Errorf("%w: %d and %d", ErrNation, proposer, recipient)
	}
	if !t.sensible(&treaty) {
		return 0, ErrTerms
	}
	if err := t.permitted(tick, &treaty); err != nil {
		return 0, err
	}
	if !t.consents(tick, &treaty, Proposer) {
		return 0, ErrKnowledge
	}
	if t.bankrupt(ledger, proposer) {
		return 0, ErrCannotPay
	}
	if err := t.able(ledger, &treaty, Proposer); err != nil {
		return 0, err
	}
	if t.discredited(&treaty, Proposer) {
		return 0, ErrCredit
	}
	if err := t.mayBorrow(&treaty, Proposer); err != nil {
		return 0, err
	}
	proposals := 0
	for _, other := range t.list {
		if other.Proposer == proposer && !other.Signed {
			proposals++
		}
	}
	place, pair := t.lastNumber(proposer, recipient)
	if proposals >= t.rules.proposals || t.last >= firstEscrow-1 || pair.last == math.MaxUint32 {
		return 0, ErrLimit
	}
	pair.last++
	treaty.id, treaty.Number = t.last+1, pair.last
	transfers := treaty.hold(Proposer)
	if answered != nil {
		transfers = append(transfers, answered.giveBack(Proposer)...)
	}
	if err := pay(ledger, transfers); err != nil {
		return 0, err
	}
	if answered != nil {
		t.remove(answered.id)
	}
	if pair.last == 1 {
		t.numbers = slices.Insert(t.numbers, place, pair)
	}
	t.numbers[place] = pair
	t.last = treaty.id
	t.list = append(t.list, treaty)
	t.drafts++
	return treaty.Number, nil
}

func (t *Treaties) sensible(treaty *Treaty) bool {
	if len(treaty.Clauses) == 0 || len(treaty.Clauses) > t.rules.terms {
		return false
	}
	var techs []content.TechRef // Nobody can learn one twice.
	var embassies, trades, peaces, pacts int
	var targets []world.NationID // One term for each says who closes its trade.
	for _, c := range treaty.Clauses {
		if c.Term == nil || !c.Term.valid(&t.rules) {
			return false
		}
		switch term := c.Term.(type) {
		case *Technology:
			if slices.Contains(techs, term.Tech) {
				return false
			}
			techs = append(techs, term.Tech)
		case *Embassy:
			embassies++
		case *Trade:
			trades++
		case *Peace:
			peaces++
		case *Pact, *Vassalage: // A vassalage takes the place of a pact.
			pacts++
		case *Annexation:
			if len(treaty.Clauses) > 1 {
				return false
			}
		case *Embargo:
			if slices.Contains(targets, term.Target) || treaty.Side(term.Target) != noSide {
				return false
			}
			targets = append(targets, term.Target)
		}
	}
	return embassies <= 1 && trades <= 1 && peaces <= 1 && pacts <= 1
}

// consents reports whether a side can do its part in every transfer of technology. It looks only at what
// that side knows and at the year, so the answer may go to that side, and to nobody else.
func (t *Treaties) consents(tick kernel.Tick, treaty *Treaty, side Side) bool {
	nation := treaty.nation(side)
	for _, c := range treaty.Clauses {
		term, ok := c.Term.(*Technology)
		if !ok {
			continue
		}
		able := t.knowledge.CanLearn
		if term.Giver == side {
			able = t.knowledge.Knows
		}
		if !t.knowledge.Available(tick, term.Tech) || !able(nation, term.Tech) {
			return false
		}
	}
	return true
}

// lastNumber returns the last number of a pair, which is 0 for a new pair, and its place in numbers.
func (t *Treaties) lastNumber(a, b world.NationID) (int, pairNumber) {
	pair := pairNumber{low: min(a, b), high: max(a, b)}
	place, ok := slices.BinarySearchFunc(t.numbers, pair, pairNumber.compare)
	if ok {
		pair = t.numbers[place]
	}
	return place, pair
}

// LastNumber returns the number of the newest proposal that there ever was between two nations, or 0. All later ones are higher.
func (t *Treaties) LastNumber(a, b world.NationID) uint32 {
	_, pair := t.lastNumber(a, b)
	return pair.last
}

// pay moves everything or nothing. Any error but ErrCannotPay means that the state cannot be trusted.
func pay(ledger *economy.Ledger, transfers []economy.Transfer) error {
	err := ledger.Move(transfers...)
	if errors.Is(err, economy.ErrInsufficient) {
		return ErrCannotPay // Without the reason, which has no business in an answer to a player.
	}
	return err
}

// Accept signs an open proposal to the nation. The terms that are due at once are fulfilled with it, and the
// agreements begin. If the nation cannot pay everything that it would have to give, or cannot give or learn a
// technology, or the two lack an embassy that an agreement needs or have the agreement already, nothing changes.
func (t *Treaties) Accept(
	tick kernel.Tick, ledger *economy.Ledger, relations *Relations, nation, other world.NationID, number uint32,
) error {
	i, err := t.proposal(tick, nation, other, number)
	if err != nil || t.list[i].Side(nation) != Recipient {
		return ErrNoTreaty
	}
	signed := 0
	for _, treaty := range t.list {
		if treaty.Signed && treaty.Side(nation) != noSide && treaty.Side(other) != noSide {
			signed++
		}
	}
	treaty := &t.list[i]
	lasting := slices.ContainsFunc(treaty.Clauses, func(c Clause) bool { return c.Term.length() > 0 })
	if lasting && signed >= t.rules.perPair {
		return ErrLimit
	}
	if err := t.permitted(tick, treaty); err != nil {
		return err
	}
	// The proposer consented with the proposal, and what it knew then it still knows.
	if !t.consents(tick, treaty, Recipient) {
		return ErrKnowledge
	}
	if t.bankrupt(ledger, nation) {
		return ErrCannotPay
	}
	if err := t.able(ledger, treaty, Recipient); err != nil {
		return err
	}
	if t.able(ledger, treaty, Proposer) != nil {
		return ErrNoTreaty // As when the proposal has lapsed, which the next Run makes it do. It must not say why.
	}
	if t.discredited(treaty, Recipient) {
		return ErrCredit
	}
	if err := t.mayBorrow(treaty, Recipient); err != nil {
		return err
	}
	// The recipient must have everything by itself, before it gets anything.
	if err := pay(ledger, treaty.hold(Recipient)); err != nil {
		return err
	}
	treaty.Signed, treaty.Since = true, tick
	if err := t.fulfil(tick, ledger, treaty); err != nil {
		return err
	}
	if err := t.begin(tick, ledger, treaty); err != nil {
		return err
	}
	if err := open(relations, treaty); err != nil {
		return err
	}
	t.revision++
	peace := treaty.makesPeace()
	var vassal world.NationID
	if _, term := treaty.vassalage(); term != nil {
		vassal = treaty.nation(term.Vassal)
	}
	if !lasting {
		t.remove(treaty.id)
	}
	if vassal != 0 {
		if err := t.submit(tick, relations, vassal); err != nil {
			return err
		}
	}
	if !peace {
		return nil
	}
	return t.endWar(tick, ledger, nation, other)
}

// open records what the signature of the agreements means for relations.
func open(relations *Relations, treaty *Treaty) error {
	for _, c := range treaty.Clauses {
		var err error
		switch term := c.Term.(type) {
		case *Embassy:
			err = relations.Record(EmbassyOpened, treaty.Proposer, treaty.Recipient)
		case *Trade:
			err = relations.Record(TradeAgreement, treaty.Proposer, treaty.Recipient)
		case *Peace:
			err = relations.Record(PeaceSigned, treaty.Proposer, treaty.Recipient)
		case *Pact:
			err = relations.Record(pactCauses[term.Level], treaty.Proposer, treaty.Recipient)
		case *Embargo:
			for _, side := range []Side{Proposer, Recipient} {
				if term.binds(side) && err == nil {
					err = relations.Record(CauseEmbargo, treaty.nation(side), term.Target)
				}
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// fulfil carries out the terms of a signed treaty that are due.
func (t *Treaties) fulfil(tick kernel.Tick, ledger *economy.Ledger, treaty *Treaty) error {
	for i := range treaty.Clauses {
		c := &treaty.Clauses[i]
		// What is paid in instalments is done when it is paid, not at a time. See loan.go.
		if _, paidLater := c.Term.(scheduled); paidLater || c.Done || tick-treaty.Since < c.Term.length() {
			continue
		}
		if err := ledger.Move(c.Term.fulfil(treaty.parties())...); err != nil {
			return fmt.Errorf("%w: a promise is not covered: %w", ErrTreaties, err)
		}
		if term, ok := c.Term.(*Technology); ok {
			if err := t.knowledge.Learn(tick, treaty.nation(term.Giver.Opposite()), term.Tech); err != nil {
				return fmt.Errorf("%w: a technology cannot be taught: %w", ErrTreaties, err)
			}
		}
		c.Done = true
		t.revision++
	}
	return nil
}

// Close ends an open proposal: the proposer withdraws it, or the recipient declines it. The proposer gets
// back what was set aside.
func (t *Treaties) Close(
	tick kernel.Tick, ledger *economy.Ledger, nation, other world.NationID, number uint32,
) error {
	i, err := t.proposal(tick, nation, other, number)
	if err != nil {
		return err
	}
	return t.drop(ledger, &t.list[i])
}

// Break ends a treaty in force. What is not yet paid goes back to the payer, and the breaker loses the
// other nation's favour and everyone's trust. A loan that the breaker lent is forgiven, and one that it
// borrowed is due at once. A treaty of which only such a debt is left cannot be broken again.
func (t *Treaties) Break(
	tick kernel.Tick, ledger *economy.Ledger, relations *Relations, nation, other world.NationID, number uint32,
) error {
	i := t.find(nation, other, number)
	if i < 0 || !t.list[i].Signed || !t.breakable(&t.list[i]) {
		return ErrNoTreaty
	}
	if err := relations.Record(TreatyBroken, nation, other); err != nil {
		return err
	}
	t.wars.Wronged(tick, nation, other)
	return t.end(tick, ledger, &t.list[i], t.list[i].Side(nation))
}

// drop removes a treaty and gives back what it holds.
func (t *Treaties) drop(ledger *economy.Ledger, treaty *Treaty) error {
	transfers := treaty.giveBack(Proposer)
	if treaty.Signed {
		transfers = append(transfers, treaty.giveBack(Recipient)...)
	}
	if err := ledger.Move(transfers...); err != nil {
		return fmt.Errorf("%w: a promise is not covered: %w", ErrTreaties, err)
	}
	signed := treaty.Signed
	t.remove(treaty.id)
	if signed {
		t.revision++
		t.forget()
	}
	return nil
}

func (t *Treaties) remove(id uint32) {
	t.drafts++
	t.contracts = slices.DeleteFunc(t.contracts, func(k contract) bool { return k.treaty == id })
	t.list = slices.DeleteFunc(t.list, func(treaty Treaty) bool { return treaty.id == id })
}

// Run ends the proposals that nobody answered in time, or whose proposer has lost its credit or can no longer do
// its part, and the vassalages whose overlord has no land. It carries out the terms that are due, with the
// instalments of subsidies and loans on the hour. Call it at the economy cadence. A nation that has met a long
// obligation by the end of its treaty is trusted more.
func (t *Treaties) Run(tick kernel.Tick, ledger *economy.Ledger, relations *Relations) error {
	if err := t.dropBankrupt(ledger); err != nil {
		return err
	}
	if err := t.freeLandless(tick, relations); err != nil {
		return err
	}
	if tick%kernel.Tick(kernel.Governance) == 0 {
		if err := t.collect(tick, ledger, relations); err != nil {
			return err
		}
	}
	for i := 0; i < len(t.list); {
		treaty := &t.list[i]
		if t.expired(*treaty, tick) ||
			!treaty.Signed && (t.discredited(treaty, Proposer) || t.able(ledger, treaty, Proposer) != nil) {
			if err := t.drop(ledger, treaty); err != nil {
				return err
			}
			continue
		}
		if treaty.Signed {
			if err := t.fulfil(tick, ledger, treaty); err != nil {
				return err
			}
			if !slices.ContainsFunc(treaty.Clauses, func(c Clause) bool { return !c.Done }) {
				if err := t.reward(tick, relations, treaty); err != nil {
					return err
				}
				t.remove(treaty.id)
				continue
			}
		}
		i++
	}
	t.forget()
	t.pruneParting(tick)
	return t.Check(ledger, relations)
}

// reward records that a treaty was kept to its end by each side that was bound for long enough. Without
// that condition, friends could build a reputation by paying each other a coin every hour.
func (t *Treaties) reward(tick kernel.Tick, relations *Relations, treaty *Treaty) error {
	if t.failed(treaty) {
		return nil
	}
	for _, nation := range []world.NationID{treaty.Proposer, treaty.Recipient} {
		side := treaty.Side(nation)
		if !slices.ContainsFunc(treaty.Clauses, func(c Clause) bool {
			_, paidLater := c.Term.(scheduled)
			return !paidLater && c.Term.binds(side) && c.Term.length() >= t.rules.kept
		}) && !t.trustContract(tick, treaty, side) {
			continue
		}
		other := treaty.Proposer
		if side == Proposer {
			other = treaty.Recipient
		}
		if err := relations.Record(TreatyKept, nation, other); err != nil {
			return err
		}
	}
	return nil
}

// Check proves that the escrow of each treaty holds exactly what its terms have promised, that no other
// escrow of a treaty exists, and that all nations are in the match. The error wraps ErrTreaties.
func (t *Treaties) Check(ledger *economy.Ledger, relations *Relations) error {
	if err := t.checkContracts(); err != nil {
		return err
	}
	for _, p := range t.partings {
		if _, ok := relations.Relation(p.breaker, p.other); !ok {
			return fmt.Errorf("%w: a broken pact with a missing nation", ErrTreaties)
		}
	}
	if err := t.checkVassals(); err != nil {
		return err
	}
	covered := map[economy.Account]bool{} // For lookup only.
	for i := range t.list {
		treaty := &t.list[i]
		if _, ok := relations.Relation(treaty.Proposer, treaty.Recipient); !ok {
			return fmt.Errorf("%w: a treaty with a missing nation", ErrTreaties)
		}
		for _, c := range treaty.Clauses {
			if term, ok := c.Term.(*Embargo); ok {
				if _, ok := relations.Relation(treaty.Proposer, term.Target); !ok {
					return fmt.Errorf("%w: an embargo on a missing nation", ErrTreaties)
				}
			}
		}
		if _, level := treaty.pact(); level != NoPact && t.wars.AtWar(treaty.Proposer, treaty.Recipient) {
			return fmt.Errorf("%w: a pact between two nations at war", ErrTreaties)
		}
		if !t.keepsConsent(treaty) {
			return fmt.Errorf("%w: a proposal of a technology that its proposer cannot give or learn", ErrTreaties)
		}
		promised := map[economy.Asset]kernel.Quantity{} // For lookup only.
		transfers := treaty.giveBack(Proposer)
		if treaty.Signed {
			transfers = append(transfers, treaty.giveBack(Recipient)...)
		}
		for _, transfer := range transfers {
			sum, err := promised[transfer.Asset].Add(transfer.Amount)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrTreaties, err)
			}
			promised[transfer.Asset] = sum
		}
		account := treaty.parties().escrow
		covered[account] = true
		for _, asset := range t.rules.assets {
			if ledger.Balance(account, asset) != promised[asset] {
				return fmt.Errorf("%w: an escrow does not hold what was promised", ErrTreaties)
			}
		}
	}
	for _, account := range ledger.Accounts() {
		if account.Kind() == economy.KindEscrow && account.ID() >= firstEscrow && !covered[account] {
			return fmt.Errorf("%w: an escrow without a treaty", ErrTreaties)
		}
	}
	return nil
}

// keepsConsent reports whether the proposer can still do its part in every transfer of technology. It may have
// learned what it wanted in another way.
func (t *Treaties) keepsConsent(treaty *Treaty) bool {
	return !slices.ContainsFunc(treaty.Clauses, func(c Clause) bool {
		term, ok := c.Term.(*Technology)
		return ok && !t.knowledge.Knows(treaty.Proposer, term.Tech) &&
			(term.Giver == Proposer || !c.Done && !t.knowledge.CanLearn(treaty.Proposer, term.Tech))
	})
}

// State implements [kernel.Stateful]. When reading, use a value from [NewTreaties], and then [Treaties.Teach]
// and [Treaties.Check] once the ledger, the relations and the knowledge are there too.
func (t *Treaties) State(c *kernel.Coder) {
	kernel.CodeInt(c, &t.last)
	kernel.CodeList(c, &t.list, func(c *kernel.Coder, treaty *Treaty) {
		kernel.CodeInt(c, &treaty.id)
		kernel.CodeInt(c, &treaty.Number)
		kernel.CodeInt(c, &treaty.Proposer)
		kernel.CodeInt(c, &treaty.Recipient)
		c.Bool(&treaty.Signed)
		kernel.CodeInt(c, &treaty.Since)
		kernel.CodeList(c, &treaty.Clauses, codeClause)
	})
	kernel.CodeList(c, &t.numbers, func(c *kernel.Coder, p *pairNumber) {
		kernel.CodeInt(c, &p.low)
		kernel.CodeInt(c, &p.high)
		kernel.CodeInt(c, &p.last)
	})
	if c.Reading() && c.Err() == nil {
		t.pacts.read = false
		t.checkRead(c)
	}
}

func codeClause(c *kernel.Coder, clause *Clause) {
	c.Bool(&clause.Done)
	kind := noTerm
	if clause.Term != nil {
		kind = clause.Term.kind()
	}
	kernel.CodeInt(c, &kind)
	if c.Reading() && c.Err() == nil {
		if clause.Term = blankTerm(kind); clause.Term == nil {
			c.Fail("%d is not a kind of term", kind)
		}
	}
	if clause.Term != nil {
		clause.Term.code(c)
	}
}

// checkRead checks what the methods rely on.
func (t *Treaties) checkRead(c *kernel.Coder) {
	for i, p := range t.numbers {
		if p.low == 0 || p.low >= p.high || p.last == 0 || i > 0 && t.numbers[i-1].compare(p) >= 0 {
			c.Fail("the treaty numbers of a pair are not valid")
			return
		}
	}
	if t.last >= firstEscrow {
		c.Fail("the last treaty is out of range")
	}
	previous := uint32(0)
	for i, treaty := range t.list {
		_, pair := t.lastNumber(treaty.Proposer, treaty.Recipient)
		done := 0
		for _, clause := range treaty.Clauses {
			if clause.Done {
				done++
			}
			if pact, ok := clause.Term.(*Pact); ok && pact.Ended && !clause.Done {
				c.Fail("a pact that has ended is in force")
			}
		}
		switch {
		case treaty.id <= previous || treaty.id > t.last:
			c.Fail("treaties are out of order")
		case treaty.Number == 0 || treaty.Number > pair.last ||
			t.find(treaty.Proposer, treaty.Recipient, treaty.Number) != i:
			c.Fail("the number of a treaty is not valid")
		case treaty.Since < 0 || !t.sensible(&treaty) || done == len(treaty.Clauses) || done > 0 && !treaty.Signed:
			c.Fail("a treaty is not valid")
		}
		previous = treaty.id
	}
}
