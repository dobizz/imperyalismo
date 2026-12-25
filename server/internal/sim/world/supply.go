package world

// SupplyStage is how badly a unit is off for supply. The rules are in sim/military. The numbers are those of
// the protocol.
type SupplyStage uint8

// The stages, from best to worst.
const (
	Supplied SupplyStage = iota
	OnRations
	ShortOfSupply
	StarvingUnit
)

// Supply is what a unit lacks that is not fully supplied, as far as its owner is told.
type Supply struct {
	Unit  UnitID
	Stage SupplyStage
	// Dry is set if it lacks another good than food, such as gunpowder.
	Dry bool
}
