// Package trade is the world market: offers with escrow, their matching, tariffs, embargoes, and the cargo
// that travels from the seller to the buyer. The rules are in the Market section of
// docs/design/gameplay.md.
//
// Goods and money move only through the [economy.Ledger]. What an offer sets aside is in an escrow account of
// its own, and what is under way in a cargo account of its own. [Market.Check] proves both.
package trade
