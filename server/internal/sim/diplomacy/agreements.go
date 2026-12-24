package diplomacy

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The terms in this file move nothing. Each lasts some hours from the signature, and is in force until its
// clause is done, or the treaty is broken. [Treaties] says what that means for others.

// standing is what these terms have in common.
type standing struct {
	// Hours is how long the term lasts.
	Hours int64
}

func (s *standing) code(c *kernel.Coder)                     { kernel.CodeInt(c, &s.Hours) }
func (s *standing) length() kernel.Tick                      { return hours(s.Hours) }
func (s *standing) lasts(r *treatyRules) bool                { return s.Hours >= r.shortest && s.Hours <= r.longest }
func (*standing) hold(*parties, Side) []economy.Transfer     { return nil }
func (*standing) giveBack(*parties, Side) []economy.Transfer { return nil }
func (*standing) fulfil(*parties) []economy.Transfer         { return nil }

// Embassy opens an embassy, which works in both directions. Each of the two sees rough figures about the other,
// and they can sign agreements that need one.
type Embassy struct{ standing }

// NewEmbassy returns an embassy that lasts some hours.
func NewEmbassy(hours int64) *Embassy { return &Embassy{standing{hours}} }

func (*Embassy) kind() termKind              { return kindEmbassy }
func (t *Embassy) valid(r *treatyRules) bool { return t.lasts(r) }
func (*Embassy) binds(Side) bool             { return true }

// Trade limits the tariffs that the two take from each other.
type Trade struct{ standing }

// NewTrade returns a trade agreement that lasts some hours.
func NewTrade(hours int64) *Trade { return &Trade{standing{hours}} }

func (*Trade) kind() termKind              { return kindTrade }
func (t *Trade) valid(r *treatyRules) bool { return t.lasts(r) }
func (*Trade) binds(Side) bool             { return true }

// Embargo closes trade between the sides that promise it and a third nation, whatever those have set
// themselves.
type Embargo struct {
	standing
	ByProposer, ByRecipient bool
	// Target is the third nation. It must be one of the match.
	Target world.NationID
}

// NewEmbargo returns an embargo that lasts some hours.
func NewEmbargo(byProposer, byRecipient bool, target world.NationID, hours int64) *Embargo {
	return &Embargo{standing{hours}, byProposer, byRecipient, target}
}

func (*Embargo) kind() termKind { return kindEmbargo }

func (t *Embargo) code(c *kernel.Coder) {
	c.Bool(&t.ByProposer)
	c.Bool(&t.ByRecipient)
	kernel.CodeInt(c, &t.Target)
	t.standing.code(c)
}

func (t *Embargo) valid(r *treatyRules) bool {
	return (t.ByProposer || t.ByRecipient) && t.Target != 0 && t.lasts(r)
}

func (t *Embargo) binds(side Side) bool {
	return side == Proposer && t.ByProposer || side == Recipient && t.ByRecipient
}
