// Package state puts the parts of a match together: the world, the ledger, the relations and what each
// nation sees. It is where the tick loop, state hashes and snapshots of a real match come from.
//
// To add a part of the state, add a field to [State], code it in [State.State], create it in [New], and
// decide in the tests of sim/vision who may see it. To add a system, add it to rules.go. To add a kind of
// command, add it to decode in commands.go.
package state
