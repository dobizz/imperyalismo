// Package victory decides who has lost the game, and when a match is over because one nation is left. Scores and the end
// of a match by time are tasks P7-09 and P7-10. The rules are in the Elimination section of docs/design/gameplay.md.
//
// It only judges and remembers. What happens to the land and the rest of a nation that lost is in package state.
package victory
