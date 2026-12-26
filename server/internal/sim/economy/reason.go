package economy

import "fmt"

// Reason says why goods or money move. It decides whether the move may create or destroy them.
type Reason uint8

// The reasons. Saved ledgers hold these numbers, so add new reasons at the end.
const (
	noReason Reason = iota

	// Sources, which create.

	Endowment  // What a nation owns when the match starts.
	Extraction // Goods taken from the land or sea.
	Production // The outputs of a recipe.
	Coinage    // Money struck from precious metal. MintedMetal destroys the metal.
	Taxation   // Money from the population.

	// Sinks, which destroy.

	Consumption   // Food and luxuries used by the population.
	RecipeInput   // The inputs of a recipe.
	MintedMetal   // Precious metal turned into money.
	Construction  // The cost of a building.
	Recruitment   // The cost of a unit.
	Training      // The cost of training a worker.
	Research      // The cost of a technology.
	Upkeep        // Money for buildings, units and administrators.
	Interest      // Money paid on debt.
	MilitaryStock // Food, gunpowder and other goods used by units.
	Loss          // Goods sunk, burnt or spoilt.

	// Transfers, which do neither.

	Escrow     // Set aside for an offer, a building or a treaty.
	Release    // Given back from escrow.
	Trade      // A sale.
	Tariff     // A tax on a sale.
	Shipment   // Loaded for transport, or unloaded.
	Capture    // Taken by a raider or an occupier.
	Agreement  // A term of a treaty: a gift, subsidy, loan, tribute or payment for peace.
	Annexation // Taken over with a nation that joined another.

	// Debt. Both are only for the treasury of an [Economy], which keeps count of what each nation owes.

	Borrowing // A source: money lent to a nation that cannot pay its upkeep or interest.
	Repayment // A sink: money that pays back a debt.

	// Liquidation of a nation that would go bankrupt. Both are only for [Economy.Liquidate].

	Liquidated  // A sink: goods sold to pay a debt.
	Liquidation // A source: the money for them.

	// reasonCount is the number of values above, for tables indexed by Reason.
	reasonCount = iota
)

// oldReasons is how many reasons a ledger had before version 14 of snapshots, which added those after it.
const oldReasons = int(Liquidated)

// flow is the effect of a reason on the total in the match.
type flow uint8

const (
	transfers flow = iota
	creates
	destroys
)

// scope is the kind of asset that a reason may move.
type scope uint8

const (
	anything scope = iota
	onlyGoods
	onlyMoney
)

type reasonRule struct {
	name  string
	flow  flow
	scope scope
}

var reasonRules = [reasonCount]reasonRule{
	Endowment:  {"endowment", creates, anything},
	Extraction: {"extraction", creates, onlyGoods},
	Production: {"production", creates, onlyGoods},
	Coinage:    {"coinage", creates, onlyMoney},
	Taxation:   {"taxation", creates, onlyMoney},

	Consumption:   {"consumption", destroys, onlyGoods},
	RecipeInput:   {"recipe input", destroys, onlyGoods},
	MintedMetal:   {"minted metal", destroys, onlyGoods},
	Construction:  {"construction", destroys, anything},
	Recruitment:   {"recruitment", destroys, anything},
	Training:      {"training", destroys, anything},
	Research:      {"research", destroys, anything},
	Upkeep:        {"upkeep", destroys, onlyMoney},
	Interest:      {"interest", destroys, onlyMoney},
	MilitaryStock: {"military stock", destroys, onlyGoods},
	Loss:          {"loss", destroys, onlyGoods},

	Escrow:     {"escrow", transfers, anything},
	Release:    {"release", transfers, anything},
	Trade:      {"trade", transfers, anything},
	Tariff:     {"tariff", transfers, onlyMoney},
	Shipment:   {"shipment", transfers, onlyGoods},
	Capture:    {"capture", transfers, anything},
	Agreement:  {"agreement", transfers, anything},
	Annexation: {"annexation", transfers, anything},

	Borrowing: {"borrowing", creates, onlyMoney},
	Repayment: {"repayment", destroys, onlyMoney},

	Liquidated:  {"liquidated", destroys, onlyGoods},
	Liquidation: {"liquidation", creates, onlyMoney},
}

func (r Reason) known() bool { return r > noReason && r < reasonCount }

// String returns the name in lowercase.
func (r Reason) String() string {
	if !r.known() {
		return fmt.Sprintf("Reason(%d)", uint8(r))
	}
	return reasonRules[r].name
}

// IsSource reports whether moves for this reason create goods or money.
func (r Reason) IsSource() bool { return r.known() && reasonRules[r].flow == creates }

// IsSink reports whether moves for this reason destroy goods or money.
func (r Reason) IsSink() bool { return r.known() && reasonRules[r].flow == destroys }

// allows reports whether the reason may move money, or else goods.
func (r Reason) allows(money bool) bool {
	switch reasonRules[r].scope {
	case onlyGoods:
		return !money
	case onlyMoney:
		return money
	default:
		return true
	}
}
