// Package anticheat collects abuse signals: signs that a player may be cheating, for a person to look into. Prevention itself
// lives in sim/vision and command validation.
//
// A signal has no effect on a match, an account or an answer to a client. Nothing here is for players, bots or agents, so only
// cmd/gameserver may import this package. The signals and their numbers are described under "Detection" in
// docs/design/anti-cheat.md.
package anticheat
