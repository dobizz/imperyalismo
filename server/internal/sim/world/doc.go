// Package world defines the match state: map tiles, provinces, nations and entities.
//
// # Secrecy
//
// Everything in a [World] is secret, including IDs, which reveal how many entities exist. Only
// sim/vision may turn it into data for players, bots and MCP agents. Do not log it, and do not put
// its errors in front of a player.
//
// # Determinism
//
// IDs are never reused and everything is stored and iterated in ID order. IDs of provinces, towns
// and nations follow the order of their content keys, so the same content and the same nations
// always give the same world. IDs of deposits follow the map, row by row from the north-west.
//
// # State
//
// The whole state is the content, the tiles, and for each kind of entity its rows and the last ID
// that was given out. That last ID matters: without it a restored world would reuse IDs. Anything
// else kept here must be derivable from these, so that a snapshot or a hash can leave it out. The
// State method lists every field that is hashed and saved, and a test fails if one is missing.
//
// This package may use the quantities and random streams of sim/kernel, so the kernel never imports
// it. The tick loop accepts any type of world instead.
package world
