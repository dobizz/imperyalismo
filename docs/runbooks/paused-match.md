# A match was paused because its ledger does not add up

After every economy tick the server checks that no goods, money or debts appeared or vanished, see [Ledger audit](../design/architecture.md#ledger-audit). If they did, it pauses that match and nothing else. The match stays paused, also after a restart, until you resume it.

**You notice it** by the error `the ledger does not add up, so the match is paused` in the log, or by the metric `match_ledger_mismatches_total`.

**Keep the details secret.** They come from the whole state of the match, which no player may know.

## 1. See what is wrong

```bash
cd server && go run ./cmd/admin paused
```

Each line has the match, the tick and the details:

| Field | Meaning |
| --- | --- |
| `last_good_tick` | The last economy tick after which everything added up. The error came after it |
| `discrepancies` | What does not add up: the asset, where `$money` is money, with the expected and the actual amount in thousandths |
| `problem` | `total`: the accounts hold more or less than was created and not destroyed. `below zero`: one account does. `impossible flow`: a source or sink is below zero, or a transfer created something. `debt`: the debts are not what was lent. `overflow`: too large to add up |
| `where` | The account or the reason, if it is a single one |
| `found` | How many there are. At most 50 are listed |
| `error` | What the rules reported, if they noticed it themselves |

## 2. Find the cause

```bash
cd server && go run ./cmd/replay MATCH_ID
```

This plays the match again from its log, up to the last recorded hash, and changes nothing.

- **All hashes are equal:** the match was sound until then. The cause is in the ticks after it: a bug in the rules, or a fault of that server, such as its memory. Resuming tells which.
- **There is a difference:** the log, a snapshot or the state was changed, or the rules do not give the same result twice. Look at the commands that it names. Do not resume before you know more.

## 3. Resume the match

```bash
cd server && go run ./cmd/admin resume MATCH_ID
```

A server takes the match within a second or so. It loads the last good snapshot, runs the log again up to where the players were, and goes on. The time of the pause is not lost, because a match counts in ticks. Players have to reload the page. The command writes `match.resume` to the [audit trail](moderation.md#read-the-audit-trail), with the match and the tick.

If the same tick fails again, the server pauses the match again, and the rules or the log are the cause. Do not resume it over and over: file a bug with the tick and the error. Leave out the details if others can read it while the match may still go on. A fix of the rules raises the [ruleset version](../design/architecture.md#ruleset-version), and a match does not change rules, so this match can then not go on.
