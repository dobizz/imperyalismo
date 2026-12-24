package world

// Watch is a province that a nation sees although nothing of its own is near, because a spy scouts it. The rules
// of spies are in sim/espionage.
type Watch struct {
	Nation   NationID
	Province ProvinceID
}
