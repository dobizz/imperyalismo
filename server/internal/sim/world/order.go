package world

// OrderKind is what a unit was told to do. The numbers are those of the protocol. The rules are in
// sim/military.
type OrderKind uint8

// The kinds of orders. A unit without an order has NoOrder.
const (
	NoOrder OrderKind = iota
	OrderMove
	OrderAttackMove
	OrderAttack
	OrderPatrol
	OrderGuard
	// OrderEmbark is that of a land unit that goes aboard a ship, and OrderDisembark that of a ship that lands
	// who is aboard.
	OrderEmbark
	OrderDisembark
	// OrderKinds is how many there are.
	OrderKinds
)

// Stance is what a unit does about hostile units by itself. The numbers are those of the protocol.
type Stance uint8

// The stances. Units start with DefensiveStance.
const (
	HoldStance Stance = iota + 1
	DefensiveStance
	AggressiveStance
)

// Valid reports whether there is such a stance.
func (s Stance) Valid() bool { return s >= HoldStance && s <= AggressiveStance }

// Order is what a unit was told to do, for the player that owns it.
type Order struct {
	Unit   UnitID
	Stance Stance
	Kind   OrderKind
	// Goal is where the unit will stand after a move, the hex that it guards, or the one where it lands its
	// passengers.
	Goal Hex
	// Points holds the hexes of a patrol, from the one where it began. Nobody may change it.
	Points []Hex
	// Enemy is the number of the [Contact] that the unit was told to attack.
	Enemy uint64
	// Ward is the unit that it guards, or the ship that it goes aboard, or 0.
	Ward UnitID
	// Routed is true for a unit that flees and takes no orders.
	Routed bool
}

// Contact is a unit of another nation as one nation sees it.
type Contact struct {
	// Number tells this unit apart for as long as the nation goes on seeing it. A unit that goes out of
	// sight and comes back has another number, so nothing links the two. It is never 0, and means nothing
	// to other nations.
	Number uint64
	Owner  NationID
	Hex    Hex
}
