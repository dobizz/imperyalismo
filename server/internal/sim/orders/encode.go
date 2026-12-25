package orders

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// State codes the book, which version 9 of the state added. The book must be that of [New] for the world, and
// what is read is checked against it.
func (b *Book) State(c *kernel.Coder, w *world.World) {
	for i := range b.nations {
		l := &b.nations[i]
		kernel.CodeList(c, &l.reserves, func(c *kernel.Coder, a *economy.Amount) {
			c.Text((*string)(&a.Asset))
			kernel.CodeInt(c, &a.Amount)
		})
		kernel.CodeInt(c, &l.last)
		kernel.CodeList(c, &l.rules, codeEntry)
		if c.Reading() && c.Err() == nil {
			b.check(c, w, l)
		}
	}
	if c.Reading() {
		b.revision++
	}
}

func codeEntry(c *kernel.Coder, e *Entry) {
	kernel.CodeInt(c, &e.Number)
	c.Bool(&e.On)
	kernel.CodeInt(c, &e.Outcome)
	kernel.CodeInt(c, &e.Since)
	var kind Kind
	if e.Rule != nil {
		kind = e.Rule.Kind()
	}
	kernel.CodeInt(c, &kind)
	if c.Reading() && c.Err() == nil {
		if e.Rule = blankRule(kind); e.Rule == nil {
			c.Fail("no rule of kind %d", kind)
		}
	}
	if c.Err() == nil && e.Rule != nil { // Only a test of the coder leaves it out.
		e.Rule.code(c)
	}
}

func (b *Book) check(c *kernel.Coder, w *world.World, l *list) {
	for i, a := range l.reserves {
		if _, ok := slices.BinarySearch(b.assets, a.Asset); !ok || a.Amount <= 0 || a.Amount > MaxReserve ||
			i > 0 && l.reserves[i-1].Asset >= a.Asset {
			c.Fail("an impossible reserve of nation %d", l.nation)
		}
	}
	if len(l.rules) > b.most {
		c.Fail("nation %d has too many rules", l.nation)
		return
	}
	for i, e := range l.rules {
		if e.Number == 0 || e.Number > l.last || l.find(e.Number) != i || e.Outcome >= outcomeCount || e.Since < 0 ||
			!e.Rule.Valid() || !e.Rule.fits(w) {
			c.Fail("an impossible rule of nation %d", l.nation)
		}
	}
}

// StateOffers codes the offers of the rules, which version 10 of the state added.
func (b *Book) StateOffers(c *kernel.Coder) {
	for i := range b.nations {
		l := &b.nations[i]
		used := map[uint64]bool{} // For lookup only.
		for j := range l.rules {
			e := &l.rules[j]
			kernel.CodeInt(c, &e.Offer)
			if !c.Reading() || c.Err() != nil || e.Offer == 0 {
				continue
			}
			if _, trades := e.Rule.(*Trade); used[e.Offer] || !trades && e.Outcome != NotRun {
				c.Fail("an impossible offer of a rule of nation %d", l.nation)
			}
			used[e.Offer] = true
		}
	}
}
