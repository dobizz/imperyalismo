# Moderation

What moderators can do and see is in [anti-cheat.md](../design/anti-cheat.md#moderation). This page says how to use it.

## Make somebody a moderator

The person signs in once and tells you their account ID. It is `account.id` in the file that they get from "Download my data" on their account page.

```bash
cd server && go run ./cmd/admin role USER_ID moderator
```

`admin` instead of `moderator` also lets them review moderators, and `player` takes the role away, which works at once. The change is in the audit trail, but not who made it, because the program does not know you.

You need two moderators at least: nobody decides about an appeal against a sanction that they issued.

## Work on a case

1. Open "Cases" at the top of the page. Appeals come first, then reports, then signals by weight. To find somebody else, search for the whole name.
2. Open the case. From then on you can never join the matches that this player is in now.
3. Look at the evidence of a match. Signals are hints and prove nothing. If you need to know what happened in the match, ask an operator to replay it: `cd server && go run ./cmd/replay MATCH_ID`. The operator must not play in it.
4. Issue a sanction if it is needed. The player reads the reason. Say what they did, and never mention signals, reports or other players.
5. Close the reports, and mark the signals as looked at. The person who reported is not told.

**A player whom you cannot find** may be in a match with you. The page does not tell this apart from a player who does not exist. Leave the case to another moderator.

## Read the audit trail

A case shows the events about its account. For everything, ask the database:

```sql
SELECT created_at, actor_id, action, target, details FROM audit_events ORDER BY created_at DESC LIMIT 100;
```

Events without an `actor_id` come from an operator with `cmd/admin`, or from an account that is deleted. `role.set` and `entitlement.grant` have the account as `target`. `match.resume` has the match in `details`:

```sql
SELECT created_at, details FROM audit_events WHERE action = 'match.resume' AND details->>'match' = 'MATCH_ID' ORDER BY created_at;
```

An event cannot be changed or deleted, also not by hand, as long as its triggers are there.
