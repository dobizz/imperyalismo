package espionage

import (
	"cmp"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Match is the rest of the match that spies act on.
type Match struct {
	World     *world.World
	Ledger    *economy.Ledger
	Economy   *economy.Economy
	Relations *diplomacy.Relations
	Tech      *tech.Tech
	// Wars is told of a spy that was caught, which gives its victim a cause for war.
	Wars *diplomacy.Wars
}

// Espionage holds the spies of all nations. Create it with [New]. It is not safe for concurrent use.
type Espionage struct {
	rules    *rules
	nations  []nation // In ID order.
	revision uint64   // See Revision.
}

type nation struct {
	id    world.NationID // It never changes.
	spies []spy          // By number.
	// last is the number of the newest spy, even if it is gone. It counts the spies of this nation alone, so it
	// tells the player nothing new.
	last    uint32
	sights  []sight // Scouted provinces, by ID.
	entries []Entry // What the player was told, oldest first.
	told    uint32  // The number of the newest entry.
}

type spy struct {
	number uint32 // Within the nation, from 1.
	skill  uint8  // From 1.
	duty   Mission
	// The rest is about a mission abroad, and zero without one.
	target     world.NationID
	province   world.ProvinceID // For Scout and Sabotage.
	technology content.TechRef  // For Steal.
	until      kernel.Tick
}

// sight is a province that a nation sees up to, but not including, a tick.
type sight struct {
	province world.ProvinceID
	until    kernel.Tick
}

// Plan is where to send a spy.
type Plan struct {
	Mission Mission
	// Target is the nation that the mission is against: the one named by the player, or the owner of the province
	// as far as the player knows.
	Target     world.NationID
	Province   world.ProvinceID // For Scout and Sabotage.
	Technology content.TechRef  // For Steal.
}

// Outcome is how a mission ended.
type Outcome uint8

// The outcomes. Saved matches hold these numbers, so add new ones at the end.
const (
	// Failure means that the spy achieved nothing.
	Failure Outcome = iota
	// Success means that the mission did what it is for.
	Success
	// Nothing means that the spy did its work, but there was nothing to steal or to sabotage.
	Nothing
	// Caught is for the nation that caught the spy of another.
	Caught
)

// Entry is a report to the player.
type Entry struct {
	Number  uint32 // Counts the entries of the nation, from 1.
	Tick    kernel.Tick
	Outcome Outcome
	Mission Mission
	// Nation is the one that the mission was against. For Caught it is the one that sent the spy.
	Nation world.NationID
	// The rest is not set for Caught: the victim learns who sent the spy, and which mission.
	Spy        uint32
	Province   world.ProvinceID
	Technology content.TechRef
	Captured   bool        // The nation lost the spy.
	Until      kernel.Tick // When a scouted province goes out of sight.
}

// New returns the state at the start of a match, in which nobody has spies.
func New(w *world.World) (*Espionage, error) {
	r, err := newRules(w.Content())
	if err != nil {
		return nil, err
	}
	e := &Espionage{rules: r}
	for n := range w.Players() {
		e.nations = append(e.nations, nation{id: n.ID})
	}
	return e, nil
}

// Revision changes whenever anything here does, so that a reader can tell that there is nothing new without
// looking. It is not part of the state.
func (e *Espionage) Revision() uint64 { return e.revision }

// Watches iterates over the provinces that nations see through spies, by nation and then province.
func (e *Espionage) Watches() iter.Seq[world.Watch] {
	return func(yield func(world.Watch) bool) {
		for i := range e.nations {
			for _, s := range e.nations[i].sights {
				if !yield(world.Watch{Nation: e.nations[i].id, Province: s.province}) {
					return
				}
			}
		}
	}
}

// Withdraw ends all spies of a nation that is gone, and what it sees through them. Its reports stay.
func (e *Espionage) Withdraw(id world.NationID) {
	for i := range e.nations {
		if n := &e.nations[i]; n.id == id {
			n.spies, n.sights = nil, nil
			e.revision++
		}
	}
}

// Has reports whether a nation has a spy with this number.
func (e *Espionage) Has(id world.NationID, number uint32) bool {
	_, s := e.find(id, number)
	return s != nil
}

// Recruit hires a spy. The result is NotAble if the nation has as many as it can, or cannot pay.
func (e *Espionage) Recruit(m Match, id world.NationID) (kernel.Result, error) {
	n := e.nation(id)
	if len(n.spies) >= e.rules.mostSpies {
		return kernel.NotAble, nil
	}
	if result, err := pay(m, id, e.rules.recruitPrice); result != kernel.Accepted {
		return result, err
	}
	n.last++
	n.spies = append(n.spies, spy{number: n.last, skill: 1})
	e.revision++
	return kernel.Accepted, nil
}

// pay takes money from the treasury of a nation, but nothing on credit. The result is NotAble if the nation lacks
// it or is insolvent.
func pay(m Match, id world.NationID, price kernel.Quantity) (kernel.Result, error) {
	account := economy.NationAccount(id)
	if m.Economy.Finances(m.Ledger, id).Stage >= economy.Insolvent || m.Ledger.Balance(account, economy.Money) < price {
		return kernel.NotAble, nil
	}
	err := m.Ledger.Move(economy.Transfer{
		From: account, To: economy.Outside, Asset: economy.Money, Amount: price, Reason: economy.Recruitment,
	})
	if err != nil {
		return 0, err
	}
	return kernel.Accepted, nil
}

// Send gives a spy that the nation [Espionage.Has] a mission, or the duty at home. The caller has checked that the
// target is another nation of the match, and a province one that the nation knows. Whatever else is wrong with them
// is hidden, so the mission starts and finds nothing.
//
// The result is Malformed if there is no such technology. It is NotAble for a reason that the nation knows from
// itself: the spy is abroad or has this duty already, the nation cannot pay or cannot learn the technology, or the
// year of the technology has not come.
func (e *Espionage) Send(m Match, tick kernel.Tick, id world.NationID, number uint32, plan Plan) (kernel.Result, error) {
	_, s := e.find(id, number)
	if plan.Mission == Steal {
		if _, ok := m.World.Content().Techs.Get(string(plan.Technology)); !ok {
			return kernel.Malformed, nil
		}
		if !m.Tech.Available(tick, plan.Technology) || !m.Tech.CanLearn(id, plan.Technology) {
			return kernel.NotAble, nil
		}
	}
	if s.duty.away() || s.duty == plan.Mission {
		return kernel.NotAble, nil
	}
	if plan.Mission == Counter {
		*s = spy{number: s.number, skill: s.skill, duty: Counter}
		e.revision++
		return kernel.Accepted, nil
	}
	if result, err := pay(m, id, e.rules.missions[plan.Mission].price); result != kernel.Accepted {
		return result, err
	}
	*s = spy{
		number: s.number, skill: s.skill, duty: plan.Mission, target: plan.Target, province: plan.Province,
		technology: plan.Technology, until: e.rules.end(plan.Mission, tick),
	}
	e.revision++
	return kernel.Accepted, nil
}

// Recall makes a spy that the nation [Espionage.Has] idle. Nothing is paid back. The result is NotAble if it is
// idle already.
func (e *Espionage) Recall(id world.NationID, number uint32) kernel.Result {
	_, s := e.find(id, number)
	if s.duty == Idle {
		return kernel.NotAble
	}
	*s = spy{number: s.number, skill: s.skill}
	e.revision++
	return kernel.Accepted
}

// Dismiss lets a spy go that the nation [Espionage.Has], whatever it does.
func (e *Espionage) Dismiss(id world.NationID, number uint32) {
	n, _ := e.find(id, number)
	n.drop(number)
	e.revision++
}

func (n *nation) drop(number uint32) {
	n.spies = slices.DeleteFunc(n.spies, func(s spy) bool { return s.number == number })
}

func (e *Espionage) nation(id world.NationID) *nation {
	i, ok := slices.BinarySearchFunc(e.nations, id, func(n nation, id world.NationID) int { return cmp.Compare(n.id, id) })
	if !ok {
		return nil
	}
	return &e.nations[i]
}

// find returns a nation and its spy with a number. The spy is nil if there is none.
func (e *Espionage) find(id world.NationID, number uint32) (*nation, *spy) {
	n := e.nation(id)
	if n == nil {
		return nil, nil
	}
	i, ok := slices.BinarySearchFunc(n.spies, number, func(s spy, number uint32) int { return cmp.Compare(s.number, number) })
	if !ok {
		return n, nil
	}
	return n, &n.spies[i]
}
