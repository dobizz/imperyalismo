// Package military simulates the armies and fleets of a match.
//
// So far it recruits, moves and disbands units, lets them fight and changes their morale. The units themselves are in
// sim/world, and their upkeep is paid by sim/economy, together with that of buildings.
// Supply, sieges and retreat follow in later tasks.
//
// A way is planned only with what the owner of a unit knows of the map, so that it tells nothing else. In the
// same way units go after others only while their nation sees them: see [Sight].
//
// # People and goods
//
// A unit is made of people and goods, and neither appears from nowhere. The goods and the money for a
// unit in training are in an account of the ledger, and its people in its entry in the queue:
//
//	people of all provinces + people in training + people of all units = constant
//
// apart from births and deaths, which are in sim/economy, units that a historical event adds, and
// those that fall in combat.
//
// Everything here is secret, like sim/world.
package military
