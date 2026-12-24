// Package espionage holds the spies of every nation, and simulates their missions, capture and counter-spying. The
// rules are in the section Technology and espionage of docs/design/gameplay.md, and the numbers in
// content/balance/espionage.yaml.
//
// The chance of success of a mission depends only on what the owner of the spy knows, and the player sees exactly
// the chance that is used. Counter-spies of the target raise only the chance of capture. Of that the player sees the
// least it can be, because anything else would reveal them.
//
// A mission that finds nothing, because of something hidden, is told apart from one that failed only after it has
// ended. Nothing hidden may decide whether it can start.
package espionage
