// Package content loads and validates the game data files in the repository's content directory.
//
// # Files
//
// Each [Kind] has one directory. It holds any number of .yaml files, in subdirectories if that
// helps, and each file is a list of entries. Which file holds an entry has no meaning. The format
// for authors is described in content/README.md.
//
// # Strictness
//
// [Load] accepts only what it fully understands and reports every problem at once in an [*Error].
// The YAML library is used only to parse: this package turns the parsed nodes into Go values
// itself, because the library stops short of the rules needed here. For example, it accepts hex
// numbers and aliases, and it cannot say which line holds a broken reference.
//
// # Adding data
//
// To add a field, add it to a struct in types.go with a `content:"name"` tag, or
// `content:"name,optional"`. Supported types are string, bool, int64, references such as
// [GoodRef], structs, and slices of these. A field of a reference type is checked against the
// loaded entries without further code. A required list must not be empty. Rules about one struct go
// in a validate method. TestSchemaIsSupported fails if a type cannot be loaded.
//
// # Rules about the economy
//
// Rules that need several entries are in economy.go. Load applies them once every entry is valid by
// itself, so content that breaks them never reaches a match:
//
//   - Buildings extract only natural goods, and recipes make only materials and finished goods.
//   - Recipes never form a loop, so no chain of them can create goods from nothing.
//   - A nation that owns money and suitable land, but no goods, can in time construct every building
//     and obtain every good.
//
// Rules about deposit regions, which also need the map and the balance numbers, are in deposits.go. Their
// kind has a directory inside that of another kind, map/deposits.
//
// Rules about unit classes and their matchups are in units.go, and everything about events in events.go.
//
// # Rules about technologies
//
// These are in techs.go, with the types:
//
//   - Prerequisites form no loop, and none dates from later than what needs it.
//   - What a technology unlocks requires it, and what requires a technology is unlocked by it.
//   - A head start belongs to one nation only: no other nation knows it at the start.
//   - Nothing known at the start dates from after [StartYear] or lacks a prerequisite.
//   - The starting packages of all nations with a head start have nearly the same value.
//
// What the design asks of the real data, but a small set may lack, is in repository_test.go: the
// full list of goods, the example recipes, the documented balance numbers, a use for each good, and a
// head start for each playable nation.
//
// # Content hash
//
// [Set.Hash] is the SHA-256 of a canonical encoding of the loaded values, so it does not depend on
// files, comments, formatting, field order or the operating system. The encoding is:
//
//	content = "imperyalismo-content-v1\n" record          one field per kind that has entries,
//	                                                      each a list of entries sorted by key
//	record  = 'm' count { length name value }             fields sorted by name
//	list    = 'l' count { value }                         in the order written
//	string  = 's' length bytes                            UTF-8; references are strings
//	integer = 'i' 8 bytes                                 two's complement
//	boolean = 'b' 1 byte                                  0 or 1
//
// Counts, lengths and integers are 8 bytes, big endian. An optional field that holds its zero value
// is left out. Writing "circa: false" therefore equals leaving it out, and adding an optional field
// to a type does not change the hash of existing content. Anything else that changes this encoding
// must also change the version in the first line.
package content
