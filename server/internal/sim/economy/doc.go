// Package economy simulates production, transport, population, markets and solvency.
//
// # The ledger
//
// Every unit of every good and every ducat in a match is held in one account of the [Ledger], and
// [Ledger.Move] is the only way to change a balance. Each move gives a [Reason]. Goods and money enter
// the match only for a reason that is a source and leave it only for one that is a sink, and the ledger
// counts both. [Ledger.Check] therefore proves at any time that nothing appeared from nowhere:
//
//	created - destroyed = the sum of all balances, for each asset
//
// All balances are secret, like everything in sim/world. Do not log them, and do not put an error of
// this package in front of a player.
package economy
