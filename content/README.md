# Game data

The loader in [server/internal/content](../server/internal/content) reads every file here and rejects all of it if anything is invalid. Its tests check these files.

Each kind of data has a directory: `map`, `nations`, `goods`, `buildings`, `units`, `techs`, `events` and `balance`. Files end in `.yaml`, have lowercase names, and hold a list of entries. You may split a kind over many files and subdirectories; only the entries matter.

```yaml
- key: example_tech            # unique in its kind: lowercase words joined by _
  name: Example technology
  sources:                     # a citable reference for each claim
    - "Author, Title (Publisher, year), page"
  circa: true                  # optional: the date is uncertain
  ahistorical: true            # optional: a game rule differs from history
  explanation: How it differs  # required if ahistorical is true, else not allowed
  available_from: 1500
  prerequisites: [other_tech]
```

## Fields

| Kind | Required | Optional |
| --- | --- | --- |
| `map`, `events` | `key`, `name`, `sources` | history |
| `nations` | `key`, `name`, `sources` | history, `head_start` (technology) |
| `techs` | `key`, `name`, `sources`, `available_from` (year) | history, `prerequisites` (technologies) |
| `goods`, `units` | `key`, `name` | `sources`, history |
| `buildings` | `key`, `name` | `sources`, history, `recipes` |
| `balance` | `key`, `value` | |

"History" means `circa`, `ahistorical` and `explanation`. A recipe has `inputs` and `outputs`, each a list of `{good: timber, amount: 2000}`. Later tasks add fields in `types.go`.

## Rules

- Numbers are whole numbers in plain digits. Quantities are in thousandths of a unit, so 2 timber is `2000`.
- Put text that looks like a number, date or `true` in quotes.
- Unknown fields, repeated fields or keys, and references to missing entries are errors.
- YAML anchors, aliases, tags and multiple documents are not allowed.
- A file may be at most 1 MiB. Symbolic links are not allowed.

A match stores a hash of all values. Comments, layout, and the file an entry is in do not affect it.

To check your changes, run `cd server && go test ./internal/content/...`.
