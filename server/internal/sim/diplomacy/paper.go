package diplomacy

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about what one nation may know of relations, reputations, treaties and proposals. The two nations of a
// treaty know the same of it, and nobody else learns that it exists.

// Standing is how a nation of the match stands, as another one knows it.
type Standing struct {
	Nation world.NationID
	// Relation is that between the two, with the points that add up to it. It is 0 for the nation itself.
	Relation int64
	Causes   []Points
	// Reputation is public.
	Reputation       int64
	ReputationCauses []Points
}

// Standings returns how all nations stand, as a nation may know it, by ID. The nation itself is among them.
func (r *Relations) Standings(nation world.NationID) []Standing {
	list := make([]Standing, 0, len(r.nations))
	for i, other := range r.nations {
		s := Standing{Nation: other, Reputation: r.reputation.value(r.trust[i]), ReputationCauses: r.trust[i].list()}
		s.Relation, _ = r.Relation(nation, other)
		s.Causes = r.RelationCauses(nation, other)
		list = append(list, s)
	}
	return list
}

// Revision changes whenever a relation or a reputation may have. It is not part of the state.
func (r *Relations) Revision() uint64 { return r.revision }

// Paper is a treaty or an open proposal as one of its nations knows it.
type Paper struct {
	Other  world.NationID
	Number uint32
	// Own is the side of the nation, which tells who proposed it.
	Own    Side
	Signed bool
	// Lapse is when a proposal ends that nobody answers, and 0 for a treaty in force.
	Lapse kernel.Tick
	// Breakable says that [Treaties.Break] would end it.
	Breakable bool
	Clauses   []PaperClause
}

// PaperClause is a term of a [Paper].
type PaperClause struct {
	Term Term // The caller must not modify it.
	Done bool
	// Due is when a term in force is paid or ends. It is 0 if it is done, in a proposal, and for what is paid in
	// instalments, of which [Treaties.Contracts] says more, or has no end.
	Due kernel.Tick
}

// Papers returns the treaties and open proposals of a nation, by the other nation and number.
func (t *Treaties) Papers(nation world.NationID) []Paper {
	var list []Paper
	for _, treaty := range t.Of(nation) {
		own := treaty.Side(nation)
		p := Paper{Other: treaty.nation(own.Opposite()), Number: treaty.Number, Own: own, Signed: treaty.Signed}
		if treaty.Signed {
			p.Breakable = t.breakable(&treaty)
		} else {
			p.Lapse = treaty.Since + t.rules.proposal
		}
		for _, c := range treaty.Clauses {
			clause := PaperClause{Term: c.Term, Done: c.Done}
			if _, paidLater := c.Term.(scheduled); treaty.Signed && !c.Done && !paidLater && c.Term.length() != forever {
				clause.Due = treaty.Since + c.Term.length()
			}
			p.Clauses = append(p.Clauses, clause)
		}
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b Paper) int {
		return cmp.Or(cmp.Compare(a.Other, b.Other), cmp.Compare(a.Number, b.Number))
	})
	return list
}

// PaperRevision changes whenever a treaty or a proposal does. It is not part of the state.
func (t *Treaties) PaperRevision() uint64 { return t.revision + t.drafts }
