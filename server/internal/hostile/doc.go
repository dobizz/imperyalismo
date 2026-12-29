// Package hostile makes the messages of an attacker, for tests that attack a server which they start themselves. What the
// attacks do with them and what they check is in tests/load/README.md.
//
// It knows the protocol only from its descriptors, so a new message or kind of command is covered without a change here. It
// is not a part of the server: nothing but tests may import it.
package hostile
