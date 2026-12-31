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

A match is active for a player while they hold a seat in it, are not eliminated, and it is not finished or cancelled. [Leaving](gameplay.md#joining-late-and-leaving) a match frees its place at once, and joining one late takes a place like any other. A player counts as premium for this limit while they hold the `infinite_match` or the `nation_pick` entitlement, because the subscription gives both and nothing else gives either. `mcp_access` and `cosmetic` do not count. The same holds for the match history. A [tutorial](gameplay.md#tutorial) is free for everybody and counts for neither.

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
- **Something new that must ask for an entitlement** gets a function from `cmd/gameserver` that answers only its own question. The [endpoint for agents](mcp-server.md#the-endpoint) does so, and has no way to `billing`. Otherwise it has to be added to both lists, in `.golangci.yml` and `billing/imports_test.go`.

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

## The store

The page `/store` shows what is for sale, what the player has and how to cancel. It is linked from the navigation and the account page, and from a refusal with `premium_required`, but never from inside a match. The [API](architecture.md#store-api) says which data come from where.

### Selling

- **The free game comes first.** The page begins with [the promise](#the-promise) and compares free and premium. Nothing is chosen beforehand, and nothing counts down.
- **The price is all that the player pays.** The catalogue has prices with every tax included, and no page or provider adds any. The page says "any tax included" and names no rate, because nobody has decided where we sell. If a tax makes a product dearer, its price in the catalogue has to rise first.
- **The currency is shown as its code,** such as `USD 5.99`, because many countries have a dollar. The server also says how many decimal places it has.
- **Nobody pays twice.** The server refuses a product that the player already has for ever or subscribes to, one with a payment on its way, and one of which other sales already give everything. The last one can be bought when that time is over, also by a player who has cancelled and changes their mind. A single payment for a time can always be repeated, and adds to the time left.
- **An unpaid attempt can be continued.** Trying again within an hour leads to the same payment, also from two tabs at the same moment.

### Paying twice

A payment page can stay open after the player has asked for another one, and both can be paid. The server prevents what it can and repairs the rest:

1. **One page per product.** The database lets a player have only one current checkout of a product. A new one takes the place of the one before.
2. **Old pages are closed,** if the provider can do that: the one that was replaced, and the others when a product is paid that nobody needs twice. PayPal cannot close a page. The server also asks what became of a replaced page, so a payment that nobody told us about is found before the player pays again.
3. **A single payment is not taken** if the store would refuse to sell the product at that moment. The player has agreed on the page, but no money moves, also not if the other sale is refunded later. While another payment for the product is on its way, the server waits for its result. It takes one payment of a player at a time.
4. **A second subscription is cancelled at once,** if an earlier sale gives all of it and goes on: a subscription that is paid and renews, or something for ever. It never renews. Of two, the one whose payment we stored first stays, whichever page is older.
5. **What was paid stays.** The month that a cancelled duplicate paid for runs beside the other one and is not added to it. So a refund of one of the two never takes back what the other one paid for.
6. **The money that a provider has already taken is not sent back by the server.** The sale is marked, the log asks for a decision, and support [refunds by hand](../runbooks/payments.md#paid-twice). The store tells the player that somebody has to look at the payment, and its number.

These are not duplicates, because the payment gives something that the player did not have: another pass, which adds its time; a subscription during a pass or in the rest of a cancelled subscription, which ends; and a subscription that gives more than the one before. The player can cancel each subscription in the store.

**For the owner to confirm:**

- [ ] Whether a duplicate is refunded always and in full, and whether the server should do it. PayPal keeps its fee.
- [ ] Whether the first month of a duplicate should be added to the other subscription instead.
- [ ] Whether a subscription should also be cancelled if it was bought on an old page during a pass or the rest of a cancelled subscription. The store refuses to sell it then.

### Coming back from the payment page

- The address only says which sale to show. What became of it comes from our own records, which only the provider changes. Nothing reads the `result` in the address.
- As long as we have heard nothing, the page says so, says that nothing is charged without a payment, and asks again every 5 seconds.

### Cancelling

- It takes one button and one question, on the page where the player subscribed. The question says what stays and until when. It never asks for a reason and never offers anything instead.
- The server says that a subscription is cancelled only after the provider confirms it. Otherwise the player reads that it may go on, and that they can also cancel it at the provider.
- A player without a name, and one who is [suspended or banned](anti-cheat.md#sanctions), can cancel too. A barred player cannot buy.
- While payments are switched off, players still see what they have bought. They have to cancel at the provider then, and the page says so.

**Not shown yet:** the monthly item ([#115](https://github.com/dobizz/imperyalismo/issues/115)), cosmetics and agent access. The catalogue must not offer them before they exist.

## Before charging anyone

- Sales tax and VAT: decide where to sell, then register, charge and file there.
- Terms of service, privacy policy and refund rules reviewed by a lawyer.
- Age check, and rules for children's accounts in each launch market.
- Cancelling is as easy as subscribing.
- Data export and account deletion work.

**Missing in the store** until [P11-08](../plan/phase-11-monetization.md#p11-08-legal-readiness) decides about them. The page says nothing about these, rather than something that nobody has checked:

- [ ] Which countries we sell to, how others are refused, and which tax a price includes.
- [ ] Who the seller is, with an address and a way to reach support. A player whose payment does not fit the sale now gets only its number.
- [ ] Links to the terms of service and the privacy policy, and whether a buyer has to agree to them.
- [ ] The right of withdrawal, and whether premium may begin before it ends.
- [ ] When and how a player gets a refund. The page only says what a refund takes back.
- [ ] The wording of the buttons to buy and to cancel in each market, and whether a confirmation or a reminder of renewal must be sent. We send none.
- [ ] The age check, and what children may buy.

## Measures

Track second-week return rate, match completion, conversion, cancellations, and server cost per active match. Infinite matches cost money forever, so review their cost monthly. Decide prices from the measured cost and a small test, not in this plan.
