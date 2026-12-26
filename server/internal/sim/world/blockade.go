package world

// Blockade is the blockade of the harbour of a province by one nation, as far as the owner of the province and that
// nation are told. The rules are in sim/military.
type Blockade struct {
	Province  ProvinceID
	Blockader NationID
	// Port says whether there is a port that it closes.
	Port bool
}
