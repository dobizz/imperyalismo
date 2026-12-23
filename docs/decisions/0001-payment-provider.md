# 0001: PayPal first, behind a provider interface

- **Status:** accepted by the owner, December 2026
- **Task:** P11-02

## Decision

Start with **PayPal**. All provider code sits behind one interface in `server/internal/billing`, so that Stripe, a merchant of record or crypto payments can be added without changing the game, the entitlements or existing purchases.

## What this costs us

PayPal is not a merchant of record, which was the original plan.

| Topic | With PayPal | Consequence |
| --- | --- | --- |
| Sales tax and VAT | "It is solely your responsibility to assess, collect, report, and remit the correct taxes" ([user agreement](https://www.paypal.com/us/legalhub/paypal/useragreement-full)) | We must register, charge and file where we sell. Settle this in P11-08 before the first real sale, for example by selling only in countries where we are ready. |
| Refunds | "If you refund a transaction, we'll retain the fees you paid" (same agreement) | Each refund costs us the fee. |
| Fees | Depend on the seller's country; see [PayPal's fee pages](https://www.paypal.com/ph/business/paypal-business-fees) | Include them when prices are set. |

These are the United States terms, read in December 2026. Check the agreement for the country of the seller's account before launch.

## Rules for the design

1. **A provider translates, the core decides.** An adapter creates a checkout, verifies a notification, reads the current state from the provider, and turns it into our own terms. Only the core writes subscriptions, purchases and entitlements.
2. **Two ways to pay.** *Recurring*: the provider charges again by itself (PayPal, Stripe). *Prepaid*: one payment buys a fixed period, which the player renews by hand (crypto, and any provider). Each adapter states which it supports, and both give the same entitlements.
3. **Payments may settle late.** A payment is pending until the provider calls it final. Crypto needs confirmations, and PayPal can hold a payment. Nothing is granted while it is pending.
4. **Not every provider can refund through an API.** An adapter says whether it can.
5. **Notifications are hints.** They can be repeated, late, lost or out of order. Verify the signature, store the event once, then read the current state from the provider. A regular check finds lost ones.
6. **Several providers at once.** Rows carry the provider's name. Old subscriptions stay with the provider that sold them.
7. **Money is a whole number of minor units and a currency.** A crypto adapter sells at a price in ordinary currency.
8. **No provider names outside its adapter**, except as data in configuration and the `provider` column.

Adding a provider means one new package, one configuration entry and passing the shared adapter test suite.

## PayPal facts used

- Webhooks are signed over `transmission_id|transmission_time|webhook_id|crc32(body)` with a certificate from the `paypal-cert-url` header, and retried up to 25 times over 3 days ([webhooks](https://developer.paypal.com/api/rest/webhooks/rest)). The adapter must accept certificate addresses only on PayPal's own hosts, because that header comes from the caller. We use the other documented way: PayPal's `verify-webhook-signature` endpoint checks the signature, so we never open that address.
- The documentation promises neither order nor single delivery, so we assume neither.
- A subscription starts as `APPROVAL_PENDING`, and the player approves it on PayPal's page ([subscriptions](https://developer.paypal.com/api/subscriptions/v1/subscriptions-create)).
