# Monetization

The game is free to play. Payments start only after the free game is stable and players return to it (phase 11).

## The promise

**Money never buys resources, units, speed, vision, extra commands or score.** There are no loot boxes and no paid currency. `billing` and `sim` share no code, and a test enforces it.

## What is sold

| Offer | Free | Premium (subscription) |
| --- | --- | --- |
| 7, 14 and 30 day matches | Yes | Yes |
| Full map, all nations, all rules | Yes | Yes |
| Nation | Random | May reserve one before the start, first come, first served |
| Infinite match | May join | May host and join |
| Active matches at once | 2 | 6 |
| Match history and replays | 30 days | As long as retained |
| MCP agent access | No | Separate add-on |
| Cosmetics (flags, map styles, unit skins) | A few | Monthly item; others sold singly |

A match is active for a player while they hold a seat in it, are not eliminated, and it is not finished or cancelled. [Leaving](gameplay.md#joining-late-and-leaving) a match frees its place at once, and joining one late takes a place like any other. A player counts as premium for this limit while they hold the `infinite_match` or the `nation_pick` entitlement, because the subscription gives both and nothing else gives either. `mcp_access` and `cosmetic` do not count.

Later options: supporter packs, scenario packs in which only the host needs to pay, private leagues, and school licenses.

## Fairness risks

| Risk | Response |
| --- | --- |
| Nation choice helps win | Balance nations within 3 points; publish win rates |
| Agents play all day and are allowed in every match | One command budget per seat, shared with the browser; seats with an agent are labelled; win rates with and without agents are published and the budget adjusted if they drift apart |
| More matches at once | No effect inside a match |

## How it works

1. The player pays on the provider's hosted page. No card data reaches our servers.
2. The provider calls our webhook. We verify the signature, store the event once, read the current state from the provider, and update `entitlements`. A regular check finds lost calls. Coming back from the payment page proves nothing.
3. The game checks `entitlements` at the moment of use: picking, hosting, or connecting an agent. Hosting an infinite match is checked twice: when it is created and when the host starts it. If the entitlement is over by then, the match stays in the lobby. Joining one is never checked. Nobody can choose a nation when joining a match that has started: it is drawn at random for everybody.

**PayPal** is the first provider, behind an interface in `billing` that leaves room for others such as Stripe or crypto. PayPal is not a merchant of record, so sales tax and VAT are our responsibility. [Decision 0001](../decisions/0001-payment-provider.md) has the reasons and the design rules, and [the payments runbook](../runbooks/payments.md) the setup. Prices and plans come from the server's configuration.

| Situation | Behaviour |
| --- | --- |
| Subscription ends mid-match | The nation and seat stay. Agent access stops when the paid period ends. |
| Host of an infinite match stops paying | It runs 30 more days. Another premium player may take over as host; otherwise it ends and is ranked. |
| Payment fails | 7 days of grace |
| Refund or dispute | Matching entitlement is revoked; no effect on past matches |

## Before charging anyone

- Sales tax and VAT: decide where to sell, then register, charge and file there.
- Terms of service, privacy policy and refund rules reviewed by a lawyer.
- Age check, and rules for children's accounts in each launch market.
- Cancelling is as easy as subscribing.
- Data export and account deletion work.

## Measures

Track second-week return rate, match completion, conversion, cancellations, and server cost per active match. Infinite matches cost money forever, so review their cost monthly. Decide prices from the measured cost and a small test, not in this plan.
