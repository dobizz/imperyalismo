# Matches are suspended because the game was updated

A match keeps the rules and the game data that it began with. After a release that changes either, the new server cannot run the matches from before. They stand still, and nothing of them is lost. How it works, and what time does meanwhile, is in [architecture.md](../design/architecture.md#matches-of-other-rules).

**You notice it** by the warning `matches are suspended` in the log of a server, which comes once when it finds them, or by the metric `matches_suspended`. Alert when `max(matches_suspended)` is above 0 for 5 minutes. Do not add the servers up, because each counts all of them.

**A paused match is something else:** its goods or money did not add up. See [paused-match.md](paused-match.md).

## 1. See which matches, and what they need

```bash
cd server && go run ./cmd/admin suspended
```

Each line has the match, the last tick that it is known to have reached, since when it is suspended, and the rules and the hash of the game data that it needs. The warning in the log has the same about the server as `this_program_has`.

If the rules are the same and only the hash differs, `content/` was changed. To find the release, look for the commit that changed the version, or for the changes of the game data from before the match stopped:

```bash
git log --oneline -S'6-1547563eea15' -- server/internal/match/ruleset/ruleset.go
git log --oneline -- content
```

## 2. Choose

| Choice | When | What it means |
| --- | --- | --- |
| Run a server of the old release | The matches matter | They go on where they stopped |
| End the match | Nobody wants it back, or the old release must not run any more | It is over for good, without a winner or results |
| Wait | You have not decided yet | Nothing gets worse in the game. What counts on the clock [goes on](../design/architecture.md#matches-of-other-rules) |

A match cannot be carried over to new rules. That is [not built yet](https://github.com/dobizz/imperyalismo/issues/77).

### Run a server of the old release

Start the release that fits, on the same database, beside the new server or in its place. It takes its matches within a second or so, by itself, and the suspension ends. The new server leaves them alone.

- **Do not roll back the database.** First check that the old release works with the tables of the new one.
- **Players must reach the server that runs their match.** The server that they ask does not pass them on to another. Nothing sends players to the right one yet, because that belongs to the [deployment](https://github.com/dobizz/imperyalismo/issues/48). Until then, run the old release in place of the new one.
- **A release from before the suspension existed** claims every match, also those of the new release, and gives back what it cannot run. It works, but a match of the new release can need a few seconds longer to start.

If the match stays suspended, the log of the old server says why. The rules and the hash must both be the same.

### End a match

```bash
cd server && go run ./cmd/admin end MATCH_ID
```

This cannot be undone. It works only for a match that is suspended, so it can never end one that runs. Players find it under their finished matches, without results, and it no longer counts towards their limit of active matches. Its log is removed [90 days later](../design/database.md#what-goes-90-days-after-the-end). The command writes `match.end` to the [audit trail](moderation.md#read-the-audit-trail), with the match and the tick.

## 3. Tell the players

The list of matches, the page of the match and the map already say that the match is suspended, because the game was updated, and that it waits for the operator. They do not say for how long, and no email is sent. Say on the channels that you have outside the game:

- whether the match goes on, and when,
- or that it was ended, and that nobody won,
- that nothing in the game runs out while it is suspended, but that requests of agents lapse after 24 hours, and paid time goes on.

When a match goes on, nobody is told by the game either. Say so beforehand.

## Before the next release

`server/internal/match/ruleset/ruleset.go` or `content/` changed since the release that runs now? Then every match that has started will be suspended. Tell the players before, or wait with the release.
