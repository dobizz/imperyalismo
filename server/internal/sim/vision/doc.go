// Package vision computes fog of war and is the only producer of player-visible state.
//
// A [Vision] follows one world. It is a system of the tick loop: [Vision.Update] runs last in every
// tick and works out what each nation sees, and everything else reads what the last update found.
//
//   - [Vision.Snapshot] is all that a player, bot or agent may receive about the world.
//   - [Vision.Unit] finds the unit that a player means by an ID in a command.
//   - [Vision.Known] is the map that paths are planned on.
//   - [Vision.Level] says how well a nation knows a hex, for rules that must treat a hidden target
//     and a missing one alike.
//
// # State
//
// What nations remember and the IDs of the units they see are part of the match state, because they
// depend on the past. It is kept apart
// from the world: [Vision.AppendMemory] encodes it for state hashes and snapshots, and [Restore]
// reads it back. What they see now follows from the world and is not saved.
package vision
