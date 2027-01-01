import { expect, test } from "vitest";
import { moment } from "../admin/moderation";
import type { Sale } from "./store";
import { GRACE_UNTIL, offer, PAID_UNTIL, PRICE, right, sale } from "./testStore";
import {
  cancelText,
  formatPrice,
  gifts,
  obstacleText,
  priceText,
  saleText,
  termsText,
} from "./words";

/** Without the space that keeps the currency and the amount on one line. */
const price = (minor: number, currency: string, places: number) =>
  formatPrice({ minor, currency, places }).replace(/\s/g, " ");
const flat = (text: string) => text.replace(/\s/g, " ");

test("an amount is shown exactly, in the places that the server names", () => {
  expect(price(599, "USD", 2)).toBe("USD 5.99");
  expect(price(5, "EUR", 2)).toBe("EUR 0.05");
  expect(price(600, "JPY", 0)).toBe("JPY 600");
  expect(price(1234, "KWD", 3)).toBe("KWD 1.234");
  // The browser would give the forint no places, and show a hundred times the price.
  expect(price(199_000, "HUF", 2)).toBe("HUF 1,990.00");
  // More digits than a floating-point number has.
  expect(price(Number.MAX_SAFE_INTEGER, "USD", 2)).toBe("USD 90,071,992,547,409.91");
});

test.each([
  [true, { months: 1, days: 0 }, "USD 5.99 every month", "renews by itself"],
  [true, { months: 3, days: 0 }, "USD 5.99 every 3 months", "renews by itself"],
  [true, { months: 12, days: 0 }, "USD 5.99 every year", "renews by itself"],
  [true, { months: 0, days: 1 }, "USD 5.99 every day", "renews by itself"],
  [true, { months: 1, days: 1 }, "USD 5.99 every 1 month and 1 day", "renews by itself"],
  [false, { months: 0, days: 30 }, "USD 5.99 once for 30 days", "never renews"],
  [false, { months: 0, days: 0 }, "USD 5.99 once", "does not end"],
])("says what is paid and when: %s %o", (recurring, period, text, terms) => {
  const one = offer({ price: PRICE, recurring, period });
  expect(flat(priceText(one))).toBe(text);
  expect(termsText(one)).toContain(terms);
});

test("says what a product gives, and more of premium only with premium", () => {
  expect(
    gifts([{ key: "infinite_match", item: "" }])
      .map(({ text }) => text)
      .join(),
  ).toMatch("Up to 6 active matches at once");
  expect(
    gifts([
      { key: "mcp_access", item: "" },
      { key: "cosmetic", item: "flag" },
      { key: "new_thing", item: "" },
    ]).map(({ text }) => text),
  ).toEqual(["Connect an AI agent", "Cosmetic: flag", "new_thing"]);
});

test("says why something cannot be bought", () => {
  expect(obstacleText(offer())).toBe("");
  expect(obstacleText(offer({ obstacle: "owned" }))).toMatch("You have this subscription");
  expect(obstacleText(offer({ obstacle: "owned", recurring: false }))).toMatch("already");
  expect(obstacleText(offer({ obstacle: "pending" }))).toMatch("on its way");
  expect(obstacleText(offer({ obstacle: "covered", covered_until: PAID_UNTIL }))).toMatch(
    moment(PAID_UNTIL),
  );
  expect(obstacleText(offer({ obstacle: "covered" }))).toBe(
    "You already have all that this gives.",
  );
});

const over = [right({ state: "over" })];
const single: Partial<Sale> = {
  recurring: false,
  renews: false,
  can_cancel: false,
  status: "paid",
};
test.each<[string, Partial<Sale>, string[]]>([
  ["open", { status: "open", gives: [] }, ["not heard of a payment", "nothing is charged"]],
  ["pending", { status: "pending", gives: [] }, ["has not confirmed"]],
  ["underpaid", { status: "underpaid", gives: [] }, ["does not fit", sale().id]],
  ["mismatch", { status: "mismatch", gives: [] }, ["does not fit", sale().id]],
  ["failed", { status: "failed", gives: [] }, ["Nothing was bought"]],
  ["expired", { status: "expired", gives: [] }, ["Nothing was bought"]],
  ["active", {}, ["renews on", moment(PAID_UNTIL), "5.99"]],
  ["no news of the renewal", { gives: over }, ["should have renewed on", "do not have"]],
  ["active and refunded", { gives: [], revoked: true }, ["taken back", "charges again on"]],
  [
    "in grace",
    {
      status: "past_due",
      gives: [
        right({ until: GRACE_UNTIL }),
        right({ key: "mcp_access", state: "over" }),
        right({ key: "infinite_match", until: null }),
      ],
    },
    ["did not work", moment(GRACE_UNTIL)],
  ],
  ["after the grace", { status: "past_due", gives: over }, ["is over", "may still charge"]],
  [
    "in grace and refunded",
    { status: "past_due", gives: [], revoked: true },
    ["taken back", "may still charge"],
  ],
  ["cancelled", { status: "canceled" }, ["You keep what it gives until", moment(PAID_UNTIL)]],
  ["cancelled and over", { status: "canceled", gives: over }, ["over since"]],
  [
    "cancelled and refunded",
    { status: "canceled", gives: [], revoked: true },
    ["taken back", "nothing more is charged"],
  ],
  ["for ever", { ...single, paid_until: null }, ["does not end"]],
  ["for a time", single, ["You have it until", "does not renew"]],
  ["later", { ...single, gives: [right({ state: "later" })] }, ["It begins on"]],
  ["used up", { ...single, gives: over }, ["over since"]],
  ["refunded", { ...single, status: "refunded", gives: [] }, ["was refunded"]],
  ["not taken", { duplicate: true, status: "expired", gives: [] }, ["already had", "nothing more"]],
  [
    "a second subscription",
    { duplicate: true, status: "canceled" },
    ["another subscription", "does not renew", sale().id],
  ],
  [
    "a second subscription, refunded",
    { duplicate: true, status: "canceled", gives: [], revoked: true },
    ["taken back"],
  ],
  ["a second subscription, not cancelled yet", { duplicate: true }, ["renews on"]],
  [
    "paid twice for ever",
    { ...single, duplicate: true, paid_until: null },
    ["already had this", sale().id],
  ],
  ["disputed", { ...single, status: "disputed", gives: [] }, ["until that is decided"]],
])("says what became of a sale: %s", (_, changes, parts) => {
  for (const part of parts) {
    expect(saleText(sale(changes))).toContain(part);
  }
});

test.each<[string, Partial<Sale>, string]>([
  ["paid", {}, `You keep what it gives until ${moment(PAID_UNTIL)}`],
  ["in grace", { status: "past_due" }, "ends at once"],
  ["after the grace", { status: "past_due", gives: over }, "gives you nothing now"],
  ["pending", { status: "pending", gives: [], paid_until: null }, "still arrives"],
  ["refunded", { gives: [], revoked: true }, "gives you nothing now"],
])("says before cancelling what is kept: %s", (_, changes, part) => {
  const text = cancelText(sale(changes));
  expect(text).toContain(part);
  expect(text).toContain("Test Cashier will not charge you again.");
});
