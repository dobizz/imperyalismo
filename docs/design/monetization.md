# Monetization

The game is free to play. Payments start only after the free game is stable and players return to it (phase 11).

## The promise

**Money never buys resources, units, speed, vision, extra commands or score.** There are no loot boxes and no paid currency. `billing` and `sim` share no code, and the [fairness guard](#fairness-guard) enforces it.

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

A match is active for a player while they hold a seat in it, are not eliminated, and it is not finished or cancelled. [Leaving](gameplay.md#joining-late-and-leaving) a match frees its place at once, and joining one late takes a place like any other. A player counts as premium for this limit while they hold the `infinite_match` or the `nation_pick` entitlement, because the subscription gives both and nothing else gives either. `mcp_access` and `cosmetic` do not count. The same holds for the match history.

**Match history** is the list of finished matches and their [results](gameplay.md#results). A free player no longer gets them from the moment at which a match has been over for 30 days, and gets them back with premium, because nothing is deleted. The [details](architecture.md#lobby-api) of such a match, which say who played and who won, stay for those who know its address. Players have no replays yet.

The **monthly item** does not exist yet: [#115](https://github.com/dobizz/imperyalismo/issues/115).

Later options: supporter packs, scenario packs in which only the host needs to pay, private leagues, and school licenses.

## Fairness risks

| Risk | Response |
| --- | --- |
| Nation choice helps win | Balance nations within 3 points; publish win rates |
| Agents play all day and are allowed in every match | One command budget per seat, shared with the browser; seats with an agent are labelled; win rates with and without agents are published and the budget adjusted if they drift apart |
| More matches at once | No effect inside a match |

## Fairness guard

Payment reaches a match only through the lobby, as the nation that a seat has. These checks fail if it gets another way in:

| Check | Refuses |
| --- | --- |
| Linter, `server/.golangci.yml` | A direct import between `billing` and `sim`, also in tests. Anything but `content`, the protocol and itself in `sim`. Anything but `auth`, `store` and itself in `billing`. An import of `billing` by anything but `lobby`, `cmd/gameserver`, `cmd/admin` and `cmd/e2edb` |
| `TestPaymentAndMatchesShareNoCode` | The same through other packages, naming the chain. So `match`, `gateway` and `bots` cannot reach `billing` either, and nothing that `billing` uses is part of `sim`. `httpapi` may reach it through the lobby |
| `TestOnlyBillingReadsPayments` | Use of the store's methods for payments outside `billing`, and SQL on their tables outside the files for payments and accounts |
| `TestNothingAboutPaymentReachesAMatch` | A new field in the setup of a match or in its commands, until somebody has thought about it, and any name of a payment in what the host of a match uses |
| `TestAPaidSeatPlaysTheSameMatch` | Any difference between two matches on the whole server, one with a host who has paid for everything, one with a host who has not |

- **Tests may do more.** A test may import both through the API or the lobby, but no test of `sim` may reach `billing`, and no test of `billing` may import `sim` itself.
- **The guard is checked too:** the lint job gives the linter a module with forbidden imports, and fails unless all of them are refused.
- **`cmd/gameserver` knows both,** because it puts the server together. No import rule can see what it hands to a match. The last test does, because it runs that very server.
- **Something new that must ask for an entitlement,** such as the connection of agents, has to be added to both lists, in `.golangci.yml` and `billing/imports_test.go`.

## How it works

1. The player pays on the provider's hosted page. No card data reaches our servers.
2. The provider calls our webhook. We verify the signature, store the event once, read the current state from the provider, and update `entitlements`. A regular check finds lost calls. Coming back from the payment page proves nothing.
3. The game checks `entitlements` at the moment of use: picking, hosting, or connecting an agent. Hosting an infinite match is checked twice: when it is created and when the host starts it. If the entitlement is over by then, the match stays in the lobby. Joining one is never checked. Nobody can choose a nation when joining a match that has started: it is drawn at random for everybody.

**PayPal** is the first provider, behind an interface in `billing` that leaves room for others such as Stripe or crypto. PayPal is not a merchant of record, so sales tax and VAT are our responsibility. [Decision 0001](../decisions/0001-payment-provider.md) has the reasons and the design rules, and [the payments runbook](../runbooks/payments.md) the setup. Prices and plans come from the server's configuration.

| Situation | Behaviour |
| --- | --- |
| Subscription ends mid-match | The nation and seat stay. Agent access stops when the paid period ends. |
| Host of an infinite match stops paying | It runs 30 more days. Another premium player may take over as host; otherwise it ends and is ranked. **Not built yet:** the match runs on, see [#114](https://github.com/dobizz/imperyalismo/issues/114) |
| Payment fails | 7 days of grace |
| Refund or dispute | Matching entitlement is revoked; no effect on past matches |

In detail, with all times in UTC and each deadline being the first moment without the entitlement:

- **Grace** is for a subscription whose renewal failed. It ends 7 days after the paid period, whenever we hear of the failure. The paid period is one period from the last payment. A single payment is never renewed, so it has no grace.
- **Agent access has no grace.** It stops when the paid period ends, whatever the reason.
- **Between the end of a period and the news** that the renewal was paid or failed, there is no entitlement. The regular check looks an hour after the end.
- **Paying late** gives a new period from the day of the payment, also after the grace.
- **Cancelling** keeps what was paid for. During the grace nothing is paid for, so it ends at once.
- **A refund or an open dispute** of the newest payment revokes at once everything that this sale gave, also during the grace and if the payment no longer fits the sale. What another sale or an operator gave stays. A prepaid period that follows a refunded one does not move forward.
- **A dispute that we win** gives back what is left of the paid period. A later renewal that is paid counts as usual.
- **Losing premium changes no match.** The player stays in all active matches, but cannot join or create another one while over the limit. A nation that was reserved in a lobby stays reserved, see [#116](https://github.com/dobizz/imperyalismo/issues/116).
- **News can be late, repeated or out of order.** An event only makes us read the current state, so an old one changes nothing.
- **Sanctions** do not touch payments and entitlements, see [sanctions](anti-cheat.md#sanctions).

## Before charging anyone

- Sales tax and VAT: decide where to sell, then register, charge and file there.
- Terms of service, privacy policy and refund rules reviewed by a lawyer.
- Age check, and rules for children's accounts in each launch market.
- Cancelling is as easy as subscribing.
- Data export and account deletion work.

## Measures

Track second-week return rate, match completion, conversion, cancellations, and server cost per active match. Infinite matches cost money forever, so review their cost monthly. Decide prices from the measured cost and a small test, not in this plan.
