# Payments

Payments are off until PayPal is configured. The rules behind them are in [decision 0001](../decisions/0001-payment-provider.md) and [monetization.md](../design/monetization.md).

Do not switch on real money before [P11-08](../plan/phase-11-monetization.md) is done.

## Set up the PayPal sandbox

1. Sign in at [developer.paypal.com](https://developer.paypal.com/dashboard/) with a business account. PayPal creates a sandbox business account and a sandbox personal account, which plays the customer.
2. Create a REST app for the sandbox business account. In its settings, allow subscriptions and **customer disputes**. Without permission to read disputes, nothing is ever granted.
3. Note the app's client ID and secret, and the merchant ID of the sandbox business account.
4. Create a product and a plan for each subscription, with no trial, no setup fee, no quantity, and any tax included in the price. The price and period must equal those in the catalogue. Note the plan ID, which starts with `P-`.
5. PayPal sends webhooks only to port 443 over HTTPS. For a server on your own machine, open a tunnel to port 8080.
6. Add the webhook `https://<your address>/api/billing/webhooks/paypal` to the app and note its ID. Subscribe it to:
   - `CHECKOUT.ORDER.APPROVED`, `CHECKOUT.PAYMENT-APPROVAL.REVERSED`
   - every `PAYMENT.CAPTURE.*` and `PAYMENT.SALE.*`
   - every `BILLING.SUBSCRIPTION.*`
   - every `CUSTOMER.DISPUTE.*`
7. Write the catalogue and set the variables below. Then start the server. Its log says `payments are on`.

| Variable | Value |
| --- | --- |
| `PAYPAL_ENVIRONMENT` | `sandbox` (default) or `live` |
| `PAYPAL_CLIENT_ID`, `PAYPAL_CLIENT_SECRET` | From the app |
| `PAYPAL_WEBHOOK_ID` | From the webhook, not the ID of an event |
| `PAYPAL_MERCHANT_ID` | The account that receives the money |
| `BILLING_CATALOGUE` | Path of the catalogue |

The server refuses to start if only some of them are set. Keep the secret in `.env` or the deployment's secret store, never in the repository.

## The catalogue

These are examples, not decided prices. `minor` is in cents.

```json
{
  "products": [
    {
      "key": "premium_monthly",
      "title": "Premium, monthly",
      "price": { "minor": 599, "currency": "USD" },
      "recurring": true,
      "period": { "months": 1 },
      "grants": [{ "key": "nation_pick" }, { "key": "infinite_match" }],
      "providers": { "paypal": "P-REPLACE-WITH-YOUR-PLAN" }
    },
    {
      "key": "premium_pass",
      "title": "Premium, 30 days",
      "price": { "minor": 699, "currency": "USD" },
      "period": { "days": 30 },
      "grants": [{ "key": "nation_pick" }, { "key": "infinite_match" }],
      "providers": { "paypal": "" }
    }
  ]
}
```

- A recurring product names the provider's plan. Other products have an empty value.
- A product without a period lasts for ever.
- Never remove or rename a product that was sold, or change its period or grants. Set `"retired": true` and add a new one.
- To change the price of a subscription, create a new plan and a new product. Do not change the price of a plan at PayPal: a lower payment no longer matches what was sold, so renewals stop counting.

## The regular check

`billing.Service.Reconcile` finishes interrupted work and finds lost notifications. The game server runs it when it starts and then every 5 minutes, for up to 100 events and 100 payments at a time. It is safe on several servers at once. The log line `payments checked` says what it did.

## Never tested against PayPal

The adapter follows PayPal's published documentation and is tested against a local imitation. Nobody has run it against the sandbox. Check these first, in this order:

| Check | What is uncertain |
| --- | --- |
| Buy a single product | The order's answer contains the merchant ID and the payment page |
| A webhook arrives and is accepted | PayPal confirms the signature of the untouched body. The webhook **simulator** cannot be used: PayPal does not confirm its events |
| Subscribe | How soon the first payment is listed. Until then the sale is pending |
| Refund a single payment in the PayPal dashboard | The payment becomes `REFUNDED`, and the event carries our ID |
| Refund a subscription payment | The subscription's transaction becomes `REFUNDED` |
| Open, win and lose a dispute | Disputes can be found by transaction ID for both kinds of payment |
| A payment that PayPal reverses | Which status it gets is not documented |
| Let a renewal fail | `failed_payments_count` rises at the first failure |
| Decline a payment, then try again | The order can still be paid |
| Cancel a subscription that nobody has approved yet, with a request by hand | The documentation says that PayPal refuses it. If it does not, `Close` in the adapter can use it |
| Approve a subscription on a page that is more than an hour old, and one that is days old | How long a page can be paid. It is not documented |
| Press **Subscribe** in two tabs at the same moment | PayPal may refuse the second request with the same request ID. The game then waits a second for the first one |

### The store in the sandbox

This is what is left of [P11-05](../plan/phase-11-monetization.md#p11-05-store-and-subscription-pages). `make test-e2e E2E_ARGS="--project=store"` buys and cancels in a browser, but from a stand-in that takes no money (`billingtest.Cashier`). It is in a program of its own, built with the tag `e2e`, and never in the game.

1. Do all steps of [the setup](#set-up-the-paypal-sandbox) with the catalogue above, with the plan ID in it. Set `PUBLIC_URL` to the address of the game in the browser. Start the game with `make dev`. The log says `payments are on` with `environment` `sandbox`.
2. Sign in to the game and open **Store**. The price there must equal the price at PayPal.
3. Press **Subscribe with PayPal**, sign in with the sandbox personal account and agree. Back in the game, "Your order" must change to "It renews on" by itself. Compare the date with the next payment at PayPal.
4. Reserve a nation in the lobby of a match.
5. In the store, press **Cancel the subscription** and **Yes, cancel it**. The page must say until when you keep it, PayPal must show the subscription as cancelled, and the nation can still be changed.
6. With a second player, press **Subscribe with PayPal** and then the link on PayPal's page that goes back to the shop. The store must say that it has not heard of a payment, and the account must stay free.
7. With the second player, buy **Premium, 30 days**, then refund it in the PayPal dashboard. The store must say that it was refunded, and the account must be free again.

8. With a third player, press **Subscribe with PayPal** and leave the page open. After more than an hour press it again in another tab, and pay on both pages. PayPal must show one active and one cancelled subscription, and the log must ask about a refund. Refund the cancelled one: the account must stay premium.
9. Do the same with a product that lasts for ever, if there is one. The second payment must stay approved and never be taken.

If all of this works, tick P11-05. Write what differs into the table above.

If a refund or dispute event does not lead to a sale, only the regular check finds it, within a day.

## When something is wrong

| Log message or state | Meaning |
| --- | --- |
| `a payment does not match the sale` | Money arrived, but too little, in another currency, for another plan or for another account. Nothing was granted. Look at the payment at PayPal and refund it, or grant by hand with `cmd/admin grant`, which writes `entitlement.grant` to the [audit trail](moderation.md#read-the-audit-trail). |
| `payment not taken` | The player approved a payment that does not match, or for something they already have, or the account is deleted. No money moved. With `pending` or `another payment` as the problem it is tried again. |
| `a player paid for something they already had` | See [paid twice](#paid-twice). |
| `payment page not closed` | An old payment page may still be open. Nothing to do: if it is paid, the rules for paying twice apply. |
| `payment notification refused` | Someone sent a false notification, or `PAYPAL_WEBHOOK_ID` is wrong. |
| `payment notification not processed` | PayPal or the database did not answer. PayPal tries again for 3 days. |
| `payment not checked` | The regular check failed for one payment. It is tried again. |

To see what happened to a sale, look it up by the `checkout` ID of the return address or the log:

```sql
SELECT status, provider, provider_ref, provider_status, read_at, next_check_at FROM checkouts WHERE id = '...';
```

### Paid twice

A player paid on two pages for the same thing. The [rules](../design/monetization.md#paying-twice) are that a second subscription is cancelled at the provider at once, and that the server never sends money back. Nothing at the provider reminds you, so look for these sales now and then:

```sql
SELECT c.id, c.user_id, c.provider, c.provider_ref, c.product_key, c.amount_minor, c.currency, c.duplicate_at,
  coalesce(b.status, p.status) AS state
FROM checkouts c
LEFT JOIN subscriptions b ON b.checkout_id = c.id
LEFT JOIN purchases p ON p.checkout_id = c.id
WHERE c.duplicate_at IS NOT NULL AND c.status = 'paid'
ORDER BY c.duplicate_at DESC;
```

1. Find the payment at the provider by `provider_ref`. For a subscription, check that it is cancelled there. If it is not, cancel it.
2. Refund the payment there, as the owner has decided for such cases. Until then ask the owner.
3. Within a day the store shows the refund. Only what this sale gave is taken back. The other sale goes on.

A row stays in this list after the refund. A refunded purchase has the state `refunded`; for a subscription, look at the provider.

Deleting an account makes its subscriptions due for a check, and the next one cancels them at the provider, normally within 5 minutes. If the provider is down, it tries again. This only works while the provider is configured, so before switching one off, cancel the subscriptions of deleted accounts in its dashboard.
