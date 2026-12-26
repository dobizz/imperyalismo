package diplomacy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Side is one of the two nations of a treaty.
type Side uint8

// The sides. Saved treaties hold these numbers.
const (
	noSide Side = iota
	// Proposer is the nation that made the proposal.
	Proposer
	// Recipient is the nation that the proposal was made to.
	Recipient
)

func (s Side) valid() bool { return s == Proposer || s == Recipient }

// Opposite returns the other side.
func (s Side) Opposite() Side {
	switch s {
	case Proposer:
		return Recipient
	case Recipient:
		return Proposer
	}
	return noSide
}

// Term is one thing that a treaty says. The set is closed: only this package can add a kind.
//
// To add one, write a type with these methods and give it a kind in blankTerm. Terms that only move goods
// and money need nothing else. A term that changes other state, or needs its consent, also needs a step in
// [Treaties.Accept]: ask before the ledger moves anything, and act after it did, when nothing can refuse.
//
// The methods that return transfers are called at different times. A term that moves nothing, such as a
// pact, returns nil from all of them.
type Term interface {
	kind() termKind
	// code codes the fields. It needs a pointer when reading, see blankTerm.
	code(c *kernel.Coder)
	// valid reports whether the term makes sense, whatever the state of the match.
	valid(r *treatyRules) bool
	// length is how long after the signature the term is fulfilled. It is 0 for one that is fulfilled at
	// once.
	length() kernel.Tick
	// binds reports whether the side has something to do, which it can honour or break.
	binds(side Side) bool
	// hold sets aside what the side has promised: for the proposer with the proposal, and for the recipient
	// with the signature.
	hold(p *parties, side Side) []economy.Transfer
	// giveBack returns to the side what hold set aside.
	giveBack(p *parties, side Side) []economy.Transfer
	// fulfil hands over what hold set aside.
	fulfil(p *parties) []economy.Transfer
}

// parties says whose accounts a treaty moves goods between.
type parties struct {
	proposer, recipient world.NationID
	escrow              economy.Account
}

func (p *parties) account(s Side) economy.Account {
	if s == Proposer {
		return economy.NationAccount(p.proposer)
	}
	return economy.NationAccount(p.recipient)
}

// termKind is the number of a kind of term in saved data, so add new kinds at the end.
type termKind uint8

const (
	noTerm termKind = iota
	kindPayment
	kindTechnology
	kindEmbassy
	kindTrade
	kindEmbargo
	kindSubsidy
	kindLoan
	kindPeace
	kindNonAggression
	kindDefensive
	kindAlliance
	kindVassalage
	kindAnnexation
)

// blankTerm returns a term of a kind for its fields to be read into, or nil for an unknown kind.
func blankTerm(k termKind) Term {
	switch k {
	case kindPayment:
		return new(Payment)
	case kindTechnology:
		return new(Technology)
	case kindEmbassy:
		return new(Embassy)
	case kindTrade:
		return new(Trade)
	case kindEmbargo:
		return new(Embargo)
	case kindSubsidy:
		return new(Subsidy)
	case kindLoan:
		return new(Loan)
	case kindPeace:
		return new(Peace)
	case kindNonAggression:
		return &Pact{Level: PactNonAggression}
	case kindDefensive:
		return &Pact{Level: PactDefensive}
	case kindAlliance:
		return &Pact{Level: PactAlliance}
	case kindVassalage:
		return new(Vassalage)
	case kindAnnexation:
		return new(Annexation)
	}
	return nil
}

// Payment hands over money or a good, at once or some hours after the signature. The whole amount is in
// escrow from the moment the payer has agreed, so it can be neither spent nor promised again.
type Payment struct {
	Payer  Side
	Asset  economy.Asset
	Amount kernel.Quantity
	// Hours is the time from the signature to the payment.
	Hours int64
}

func (*Payment) kind() termKind { return kindPayment }

func (t *Payment) code(c *kernel.Coder) {
	kernel.CodeInt(c, &t.Payer)
	c.Text((*string)(&t.Asset))
	kernel.CodeInt(c, &t.Amount)
	kernel.CodeInt(c, &t.Hours)
}

func (t *Payment) valid(r *treatyRules) bool {
	return t.Payer.valid() && slices.Contains(r.assets, t.Asset) && t.Amount > 0 &&
		t.Hours >= 0 && t.Hours <= r.paymentHours
}

func (t *Payment) length() kernel.Tick  { return hours(t.Hours) }
func (t *Payment) binds(side Side) bool { return side == t.Payer }

func (t *Payment) hold(p *parties, side Side) []economy.Transfer {
	if side != t.Payer {
		return nil
	}
	return t.move(p.account(side), p.escrow, economy.Escrow)
}

func (t *Payment) giveBack(p *parties, side Side) []economy.Transfer {
	if side != t.Payer {
		return nil
	}
	return t.move(p.escrow, p.account(side), economy.Release)
}

func (t *Payment) fulfil(p *parties) []economy.Transfer {
	return t.move(p.escrow, p.account(t.Payer.Opposite()), economy.Agreement)
}

func (t *Payment) move(from, to economy.Account, reason economy.Reason) []economy.Transfer {
	return []economy.Transfer{{From: from, To: to, Asset: t.Asset, Amount: t.Amount, Reason: reason}}
}

func hours(n int64) kernel.Tick { return kernel.Tick(n) * kernel.Tick(kernel.Governance) }

// Technology teaches the other nation a technology as soon as the treaty is signed. The giver keeps it. What
// it needs of the nations is checked in [Treaties], see [Knowledge].
type Technology struct {
	Giver Side
	Tech  content.TechRef
}

func (*Technology) kind() termKind { return kindTechnology }

func (t *Technology) code(c *kernel.Coder) {
	kernel.CodeInt(c, &t.Giver)
	c.Text((*string)(&t.Tech))
}

func (t *Technology) valid(r *treatyRules) bool {
	_, known := slices.BinarySearch(r.techs, t.Tech)
	return t.Giver.valid() && known
}

func (*Technology) length() kernel.Tick                        { return 0 }
func (*Technology) binds(Side) bool                            { return false }
func (*Technology) hold(*parties, Side) []economy.Transfer     { return nil }
func (*Technology) giveBack(*parties, Side) []economy.Transfer { return nil }
func (*Technology) fulfil(*parties) []economy.Transfer         { return nil }

// Knowledge is what the nations know, which package tech holds. What it says about a nation is a secret of
// that nation.
type Knowledge interface {
	// Available reports whether the year of a technology has come.
	Available(tick kernel.Tick, tech content.TechRef) bool
	// Knows reports whether a nation knows a technology.
	Knows(nation world.NationID, tech content.TechRef) bool
	// CanLearn reports whether a nation does not know a technology, but all that it needs.
	CanLearn(nation world.NationID, tech content.TechRef) bool
	// Learn gives a technology to a nation. It does nothing if the nation knows it.
	Learn(tick kernel.Tick, nation world.NationID, tech content.TechRef) error
}

// noKnowledge is the Knowledge before [Treaties.Teach]. It lets no treaty hold a technology.
type noKnowledge struct{}

func (noKnowledge) Available(kernel.Tick, content.TechRef) bool              { return false }
func (noKnowledge) Knows(world.NationID, content.TechRef) bool               { return false }
func (noKnowledge) CanLearn(world.NationID, content.TechRef) bool            { return false }
func (noKnowledge) Learn(kernel.Tick, world.NationID, content.TechRef) error { return ErrKnowledge }
