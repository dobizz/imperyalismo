// Package diplomacy simulates relations, treaties, negotiations and minor nations.
//
// [Relations] holds how each pair of nations feels about the other, and how far each nation is trusted.
// Both are the sum of the points of their causes, so that a player can always see why. The points fade
// with time, and come from content/balance/diplomacy.yaml.
//
// [Treaties] holds proposals and treaties. A treaty is a bundle of terms, and all of them take effect or
// none does. See [Term] for how to add a kind of term.
//
// Reputation is public. Relations, like everything in the simulation, reach players only through
// sim/vision, which decides who may see them.
package diplomacy
