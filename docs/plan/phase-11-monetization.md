# Phase 11: Monetization

Optional purchases that never affect fairness.

**Phase is done when:** A test purchase unlocks a nation pick, and a refund removes it.

## P11-01: Billing tables

- [ ] Done
- **Depends on:** P1-12
- **Files:** `server/migrations`, `server/internal/store`
- **Do:** Create the remaining Billing tables.
- **Verify:** Repeated event IDs are stored once.

## P11-02: Choose a provider

- [x] Done
- **Depends on:** nothing
- **Files:** `docs/decisions`
- **Do:** Compare merchants of record on fees, countries, tax and refunds, using current published terms.
- **Verify:** A written decision approved by the owner.

## P11-03: Checkout and webhooks

- [ ] Done
- **Depends on:** P11-01, P11-02
- **Files:** `server/internal/billing`
- **Do:** A provider interface as in decision 0001, and PayPal as its first adapter: hosted checkout, signature check, stored events, and safe repeat processing.
- **Verify:** A shared adapter test suite passes for PayPal and for a fake prepaid provider. Replayed, reordered, forged and lost events all end in the right state.

## P11-04: Entitlement rules

- [ ] Done
- **Depends on:** P11-03, P7-11
- **Files:** `server/internal/billing`
- **Do:** Map plans to entitlements with grace, expiry, refund and infinite host rules.
- **Verify:** Table test for each row in monetization.md.

## P11-05: Store and subscription pages

- [ ] Done
- **Depends on:** P11-04, P1-05
- **Files:** `web/src/features/store`
- **Do:** Plans, tax-inclusive prices, manage and cancel.
- **Verify:** End-to-end purchase and cancellation in the provider's test mode.

## P11-06: Cosmetics

- [ ] Done
- **Depends on:** P11-04, P9-06
- **Files:** `web/src/features/store`, `web/src/game`
- **Do:** Flags, map styles and unit skins, all readable by opponents.
- **Verify:** Skins do not change size, class outline or nation colour.

## P11-07: Fairness guard

- [ ] Done
- **Depends on:** P11-04
- **Files:** `server/.golangci.yml`, `server/internal/billing`
- **Do:** Forbid imports between billing and simulation.
- **Verify:** A test import fails the lint job; a paid and an unpaid seat produce identical state.

## P11-08: Legal readiness

- [ ] Done
- **Depends on:** P11-02, P1-14
- **Files:** `docs/runbooks/legal.md`
- **Do:** Complete the list under "Before charging anyone".
- **Verify:** Signed off by the owner and a lawyer.
