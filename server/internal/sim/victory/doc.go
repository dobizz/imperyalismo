// Package victory decides who has lost the game, and when a match is over: because one nation is left, or because its time
// is up. It also scores the nations that are left and ranks all of them at the end. The rules are in the Winning section
// of docs/design/gameplay.md.
//
// It only judges and remembers. What happens to the land and the rest of a nation that lost, and how a nation is measured
// for its score, is in package state.
package victory
