package economy

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Economy holds the buildings, the construction queue and the people of every province,
// and the debt of every nation. Goods and money are in the [Ledger].
// Create it with [New]. It is not safe for concurrent use.
//
// Methods take the world and the ledger that belong to it. An error from one that changes something means
// that the state can no longer be trusted.
type Economy struct {
	rules *rules
	// provinces holds every land province and sea zone at the position ID - 1. Those at sea stay empty.
	provinces []province
	nations   []nation // In ID order.
	// lastEscrow is the newest ID of a construction account.
	lastEscrow uint32
	// ticksPerYear is how long a game year lasts, which depends on the length of the match.
	ticksPerYear int64
	// writtenOff is what nations owed that lost the game.
	writtenOff kernel.Quantity
	revision   uint64 // See Revision.
	network    network
	// reserve is what [Economy.Keep] was told. It is not part of the state.
	reserve func(world.NationID, Asset) kernel.Quantity
}

// province is compact, because a match has hundreds.
type province struct {
	buildings []building // In the order in which they were finished.
	// runs says what each building did in the last economy tick, by position in buildings. A building that was
	// finished since then has none. worker is the nation that they worked for, which may have lost the
	// province since.
	runs   []run
	worker world.NationID
	broken []broken // Buildings that were sabotaged, by position.

	// The population is all workers.
	laborers, artisans, masters kernel.Quantity
	// unfed and wanting are the shares of the needed food and luxuries that were missing in the last
	// economy tick, from 0 to 1.
	unfed, wanting kernel.Quantity
	hunger         uint16 // Economy ticks without enough food, less the ones of recovery.

	// What the owner ordered.
	blockaded               bool // See SetBlockade.
	queue                   []work
	lastWork                uint32 // The newest ID in the queue, even if it is gone.
	newArtisans, newMasters uint16 // Workers to train.
	// ruledArtisans and ruledMasters are how many of them a standing order asked for. See [Economy.Bind].
	ruledArtisans, ruledMasters uint16
	builder                     world.NationID // The nation that gave the orders.

	// unrest is from 0 to the unrest of a rebellion, which it never holds. acquired is the economy tick at
	// which the owner got the province while that still makes it harder to govern, and otherwise 0.
	unrest   uint8
	acquired kernel.Tick

	survey     survey           // Also an order of the builder.
	surveyedBy []world.NationID // Those that know all deposits, in ID order.
}

// building is one workshop, farm, mine or other structure.
type building struct {
	kind   uint16 // Position in rules.buildings.
	option uint8  // What it extracts: the position in buildingRule.options. 0 for other buildings.
	// deposit is the one that it stands on, or 0 if it needs none here.
	deposit world.DepositID
}

// Building describes a finished building.
type Building struct {
	// Key is the key of its [content.Building].
	Key string
	// Good is what it extracts, or empty.
	Good Asset
}

// New returns an economy without buildings and people, with the rules in the content of the world.
// [Economy.Start] fills it for a new match.
func New(w *world.World) (*Economy, error) {
	size := 0
	for p := range w.Provinces() {
		size = int(p.ID)
	}
	rules, err := newRules(w, size)
	if err != nil {
		return nil, err
	}
	// Minor nations have provinces, but no economy. Their land stands still until it gets another owner.
	e := &Economy{rules: rules, provinces: make([]province, size)}
	for n := range w.Seated() {
		e.nations = append(e.nations, nation{id: n.ID, rules: rules})
	}
	return e, nil
}

// province returns the state of a province, or nil if there is none with this ID.
func (e *Economy) province(id world.ProvinceID) *province {
	if id == 0 || int(id) > len(e.provinces) {
		return nil
	}
	return &e.provinces[id-1]
}

// Buildings returns the buildings of a province in the order in which they were finished.
func (e *Economy) Buildings(id world.ProvinceID) []Building {
	p := e.province(id)
	if p == nil {
		return nil
	}
	list := make([]Building, 0, len(p.buildings))
	for _, b := range p.buildings {
		list = append(list, e.rules.describe(b))
	}
	return list
}

func (r *rules) describe(b building) Building {
	rule := &r.buildings[b.kind]
	d := Building{Key: rule.key}
	if rule.extracts {
		d.Good = rule.options[b.option].outputs[0].asset
	}
	return d
}

// Run is the economy tick: production, food, construction, training, surveys, moves of capitals, then taxes and upkeep. Hunger therefore
// shows in the production of the next tick. It ends the minute of [Ledger.LastFlows].
func (e *Economy) Run(w *world.World, l *Ledger, tick kernel.Tick) error {
	e.revision++
	e.repair(tick)
	e.settleIn(tick)
	if err := e.produce(w, l); err != nil {
		return fmt.Errorf("production: %w", err)
	}
	if err := e.eat(w, l); err != nil {
		return fmt.Errorf("food: %w", err)
	}
	if err := e.construct(w, l); err != nil {
		return fmt.Errorf("construction: %w", err)
	}
	if err := e.train(w, l); err != nil {
		return fmt.Errorf("training: %w", err)
	}
	if err := e.prospect(w, l); err != nil {
		return fmt.Errorf("surveys: %w", err)
	}
	if err := e.relocate(w, l); err != nil {
		return fmt.Errorf("moves of capitals: %w", err)
	}
	if err := e.settle(w, l, tick); err != nil {
		return fmt.Errorf("treasury: %w", err)
	}
	l.closeMinute()
	return nil
}

// Revision changes whenever anything in the economy does, so that a reader can tell that there is nothing
// new without looking. Every method that changes the state must raise it. It is not part of the state.
func (e *Economy) Revision() uint64 { return e.revision }

// share returns how much of a need is met, from 0 to 1 and rounded down. Neither may be negative. No need
// is always met.
func share(have, need kernel.Quantity) kernel.Quantity {
	if have >= need {
		return kernel.One
	}
	part, _ := have.Scale(int64(kernel.One), int64(need)) // Below 1, so it cannot overflow.
	return part
}

// part returns a share, from 0 to 1, of an amount that is not negative, rounded down.
func part(q, share kernel.Quantity) kernel.Quantity {
	result, _ := q.Mul(share) // At most q, so it cannot overflow.
	return result
}

// partUp is part, rounded up.
func partUp(q, share kernel.Quantity) kernel.Quantity { return -part(-q, share) }
