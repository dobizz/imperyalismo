package anticheat

import (
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// The kinds of signals, as they are in the database.
const (
	HiddenTargets   = "hidden_targets"
	ConstantPace    = "constant_pace"
	NoRest          = "no_rest"
	OneSidedTrades  = "one_sided_trades"
	MalformedInputs = "malformed_messages"
)

// weights says how much a signal of each kind means, from 1 to 100. None is proof.
var weights = map[string]int{
	HiddenTargets: 20, ConstantPace: 40, NoRest: 40, OneSidedTrades: 30, MalformedInputs: 30,
}

// The numbers behind the signals. Why they are what they are is in docs/design/anti-cheat.md.
const (
	hour = kernel.Tick(kernel.Governance)

	// hiddenTargets is how many commands in hiddenWindow with a target that is missing or hidden make a signal.
	hiddenTargets = 30
	hiddenWindow  = hour
	// malformedInputs is how many sockets in malformedWindow that closed over malformed input make a signal.
	malformedInputs = 5
	malformedWindow = hour

	// A trade is far from the market price if the seller got farPrice times that or more, or only that part of it or less.
	farPrice = 2
	// lopsidedTrades is how many of them between two players in lopsidedWindow make a signal, if they gave one side at least
	// lopsidedGift more than the other, and that is at least lopsidedShare percent of what they gave both.
	lopsidedTrades = 5
	lopsidedWindow = 24 * hour
	lopsidedGift   = 500 * kernel.One
	lopsidedShare  = 80
	// mostTrades is how many of them are remembered for two players.
	mostTrades = 200

	// restWindow is how long a player must go without a break of restLeast to make a signal.
	restWindow = 3 * 24 * time.Hour
	restLeast  = 3 * time.Hour
	// steadyShare is how many percent of the last steadyPauses pauses between commands must be about as long as the middle one.
	steadyShare  = 80
	steadyPauses = 200
	// steadyTolerance is how many percent a pause may differ from the middle one and still be about as long. A pause that is
	// shorter than steadyLeast is a part of one action, and a longer one than steadyMost is a break.
	steadyTolerance = 10
	steadyLeast     = 2 * time.Second
	steadyMost      = 10 * time.Minute
)

var rhythms = store.RhythmQuery{
	Window: restWindow, Ticks: int64(restWindow/time.Hour) * int64(hour),
	LeastPause: steadyLeast, MostPause: steadyMost, Pauses: steadyPauses, Tolerance: steadyTolerance,
}
