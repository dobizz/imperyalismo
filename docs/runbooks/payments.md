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

If a refund or dispute event does not lead to a sale, only the regular check finds it, within a day.

## When something is wrong

| Log message or state | Meaning |
| --- | --- |
| `a payment does not match the sale` | Money arrived, but too little, in another currency, for another plan or for another account. Nothing was granted. Look at the payment at PayPal and refund it, or grant by hand with `cmd/admin`. |
| `payment not taken` | The player approved a payment that does not match, or the account is deleted. No money moved. |
| `payment notification refused` | Someone sent a false notification, or `PAYPAL_WEBHOOK_ID` is wrong. |
| `payment notification not processed` | PayPal or the database did not answer. PayPal tries again for 3 days. |
| `payment not checked` | The regular check failed for one payment. It is tried again. |

To see what happened to a sale, look it up by the `checkout` ID of the return address or the log:

```sql
SELECT status, provider, provider_ref, provider_status, read_at, next_check_at FROM checkouts WHERE id = '...';
```

Deleting an account makes its subscriptions due for a check, and the next one cancels them at the provider, normally within 5 minutes. If the provider is down, it tries again. This only works while the provider is configured, so before switching one off, cancel the subscriptions of deleted accounts in its dashboard.
