package world

import "github.com/dobizz/imperyalismo/server/internal/sim/kernel"

// Siege is the siege of a town by one nation, as far as the holder of the town and that nation are told. The
// rules are in sim/military.
type Siege struct {
	Province ProvinceID
	Besieger NationID
	// Progress is how much of the Needed time is done.
	Progress, Needed kernel.Tick
	// Pace is by how much of a tick the progress rose in the last one, in percent. It is 0 while the siege
	// stands still or fades.
	Pace int
}
