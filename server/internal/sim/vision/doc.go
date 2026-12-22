// Package vision computes fog of war and is the only producer of player-visible state.
//
// A [Vision] follows one world. It is a system of the tick loop: [Vision.Update] runs last in every
// tick and works out what each nation sees, and everything else reads what the last update found.
package vision
