// Package orders evaluates the standing orders that run a nation while its player is away.
//
// A [Book] holds the reserves and the rules of every nation. A rule is of a kind, which implements [Rule] in a
// file of its own: train.go, trade.go, build.go, recruit.go, stance.go, fallback.go and answers.go. A kind reaches the match
// only through [World], and can do no more than a command of the player. See "Standing orders" in docs/design/gameplay.md.
package orders
