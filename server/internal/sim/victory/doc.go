// Package victory decides who has lost the game, and when a match is over because one nation is left. It also scores the
// nations that are left. The end of a match by time is task P7-10. The rules are in the Elimination and Score sections of
// docs/design/gameplay.md.
//
// It only judges and remembers. What happens to the land and the rest of a nation that lost, and how a nation is measured
// for its score, is in package state.
package victory
