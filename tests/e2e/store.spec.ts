import type { Page, TestInfo } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";
import { call } from "./players";
import { screenReady } from "./ready";

// Players buy from a made-up payment company, which stands in for the real one: it has a page of its own at another address and
// tells the server about payments through the webhook. See server/internal/billing/billingtest/cashier.go.

const SUBSCRIBE = /^Subscribe with Test Cashier for USD.5\.99 every month$/;
const FREE = "You have a free account.";
const FORGED = "00000000-0000-4000-8000-000000000000";

async function enter(page: Page, username: "alice" | "bob" | "carol", name: string) {
  await page.goto("/");
  await signIn(page, username);
  await chooseName(page, name);
}

async function newMatch(page: Page, origin: string, name: string): Promise<string> {
  const settings = { name, duration_days: 7, max_seats: 4, bots: [] };
  return (await call(page, origin, "post", "/api/matches", settings)).id;
}

/** Reserves a nation without the page, which would report a refusal as an error. */
async function reserve(page: Page, origin: string, match: string, nation: string) {
  const answer = await page.request.put(`/api/matches/${match}/nation`, {
    data: { nation },
    headers: { Origin: origin },
  });
  return [answer.status(), (await answer.json()).error];
}

const part = (page: Page, name: string) => page.getByRole("region", { name });

/** Makes something happen at the payment company that only banks, support or time can do. */
async function happen(page: Page, paymentPage: string, what: string) {
  const answer = await page.request.post(paymentPage.replace("/pay/", "/happen/"), {
    form: { do: what },
  });
  expect(answer.status(), await answer.text()).toBe(204);
}

/** Takes pictures of the whole page, which never scrolls sideways. */
async function look(page: Page, name: string, testInfo: TestInfo) {
  for (const [kind, colorScheme, width] of [
    ["phone-dark", "dark", 320],
    ["desktop-light", "light", 1280],
  ] as const) {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize({ width, height: 800 });
    const wide = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(wide, `${name} on a ${kind}`).toBe(0);
    await page.screenshot({ path: testInfo.outputPath(`${name}-${kind}.png`), fullPage: true });
  }
}

test("alice buys premium, uses it, cancels, and keeps what she has paid for", async ({
  page,
  baseURL,
}, testInfo) => {
  const origin = baseURL ?? "";
  await enter(page, "alice", "Lapulapu");
  const match = await newMatch(page, origin, "Before paying");
  expect(await reserve(page, origin, match, "france")).toEqual([403, "premium_required"]);

  await page.getByRole("link", { name: "Store", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Store" })).toBeFocused();
  await expect(page.getByText(FREE)).toBeVisible();
  await expect(page.getByText("Money never buys resources")).toBeVisible();
  await look(page, "store", testInfo);

  await page.getByRole("button", { name: SUBSCRIBE }).click();
  await screenReady(
    page.getByText("599 minor units of USD, charged again every period"),
    "the payment page",
  );
  expect(new URL(page.url()).origin).not.toBe(origin);
  await page.getByRole("button", { name: "Agree and pay" }).click();

  await screenReady(
    part(page, "Your order: Premium, monthly").getByText("It renews on"),
    "the paid order",
  );
  await expect(page).toHaveURL(/\/store\?checkout=/);
  await expect(part(page, "Your account").getByText("Reserve your nation")).toBeVisible();
  await expect(page.getByRole("button", { name: SUBSCRIBE })).toHaveCount(0);

  // It takes effect in the lobby at once: she reserves a nation, and joins more matches than a free player can.
  await page.goto(`/lobby/${match}`);
  await page.getByLabel("Nation", { exact: true }).selectOption("france");
  await page.getByRole("button", { name: "Reserve" }).click();
  await expect(page.getByText("Your nation is reserved.")).toBeVisible();
  await newMatch(page, origin, "The second");
  const third = await newMatch(page, origin, "The third");

  await page.getByRole("link", { name: "Account" }).click();
  await page.getByRole("link", { name: "See, buy or cancel in the store" }).click();
  await page.getByRole("button", { name: "Cancel the subscription" }).click();
  const question = page.getByRole("group", { name: "Cancel this subscription?" });
  await expect(question).toBeFocused();
  await expect(question.getByText(/^You keep what it gives until/)).toBeVisible();
  await look(page, "cancel", testInfo);
  await question.getByRole("button", { name: "Yes, cancel it" }).click();
  await expect(page.getByText("The subscription is cancelled.")).toBeFocused();
  const kept = part(page, "Your purchases and subscriptions").getByText(
    /^Cancelled\. You keep what it gives until .*, and nothing more is charged\.$/,
  );
  await expect(kept).toBeVisible();
  await page.reload();
  await screenReady(kept, "the cancelled subscription");
  await expect(page.getByRole("button", { name: "Cancel the subscription" })).toHaveCount(0);
  await look(page, "cancelled", testInfo);

  // The records say the same, and what she has paid for still works.
  const data = await (await page.request.get("/api/account/export")).json();
  expect(data.subscriptions).toHaveLength(1);
  const [subscription] = data.subscriptions;
  expect(subscription.status).toBe("canceled");
  const days = (Date.parse(subscription.current_period_end) - Date.now()) / 86_400_000;
  expect(days).toBeGreaterThan(27);
  expect(days).toBeLessThan(32);
  expect(data.entitlements).toHaveLength(2);
  for (const { ends_at, revoked_at } of data.entitlements) {
    expect([ends_at, revoked_at]).toEqual([subscription.current_period_end, null]);
  }
  expect(await reserve(page, origin, third, "portugal")).toEqual([200, undefined]);
});

test("bob goes back without paying, writes addresses of his own, and gains nothing", async ({
  page,
  baseURL,
}, testInfo) => {
  const origin = baseURL ?? "";
  await enter(page, "bob", "Humabon");
  const match = await newMatch(page, origin, "Never paid");
  const wantNothing = async () => {
    await screenReady(page.getByText(FREE), "what a free player has");
    await expect(part(page, "Your purchases and subscriptions")).toHaveCount(0);
    expect(await reserve(page, origin, match, "france")).toEqual([403, "premium_required"]);
  };
  const unpaid = part(page, "Your order: Premium, monthly").getByText(
    "If you did not pay, nothing was bought and nothing is charged.",
  );

  await page.goto("/store");
  await page.getByRole("button", { name: SUBSCRIBE }).click();
  await screenReady(page.getByRole("heading", { name: "Test Cashier" }), "the payment page");
  const paymentPage = page.url();
  await page.getByRole("button", { name: "Cancel and return to the game" }).click();
  await expect(page).toHaveURL(/result=cancelled$/);
  await screenReady(unpaid, "the order that was not paid");
  await wantNothing();
  await look(page, "abandoned", testInfo);

  // Trying again leads to the same payment, so nobody can pay twice by accident. The company sends him back as if he had paid.
  await page.getByRole("button", { name: SUBSCRIBE }).click();
  await expect(page).toHaveURL(paymentPage);
  await page.getByRole("button", { name: "Pay later, but go back as if paid" }).click();
  await expect(page).toHaveURL(/result=returned$/);
  await screenReady(unpaid, "the order that was not paid");
  await wantNothing();

  const { checkouts } = await (await page.request.get("/api/account/export")).json();
  expect(checkouts).toHaveLength(1);
  await page.goto(`/store?checkout=${checkouts[0].id}&result=paid&status=paid&premium=true`);
  await screenReady(unpaid, "the order that was not paid");
  await wantNothing();
  await page.goto(`/store?checkout=${FORGED}&result=returned`);
  await screenReady(part(page, "Unknown order"), "the unknown order");
  await wantNothing();

  // Nor can he tell the server that he has paid, or name a price.
  const news = { id: "event-x", invoice: `bill-${checkouts[0].id}`, order: checkouts[0].id };
  const forged = await page.request.post("/api/billing/webhooks/cashier", {
    data: news,
    headers: { "X-Prepaid-Signature": "0".repeat(64) },
  });
  expect(forged.status()).toBe(400);
  await call(page, origin, "post", "/api/billing/checkouts", {
    product: "premium_pass",
    provider: "cashier",
    price: { minor: 1, currency: "USD" },
  });
  const after = await (await page.request.get("/api/account/export")).json();
  expect(after.checkouts.map((one: { amount_minor: number }) => one.amount_minor)).toEqual([
    599, 699,
  ]);
  await page.goto("/store");
  await wantNothing();
});

test("carol sees a slow payment, a failed renewal and a refund", async ({ page }, testInfo) => {
  await enter(page, "carol", "Sulayman");
  await page.goto("/store");
  await page.getByRole("button", { name: SUBSCRIBE }).click();
  await screenReady(page.getByRole("heading", { name: "Test Cashier" }), "the payment page");
  const paymentPage = page.url();
  await page.getByRole("button", { name: "Pay by slow transfer" }).click();
  const order = part(page, "Your order: Premium, monthly");
  await expect(order.getByText("Test Cashier has not confirmed your payment yet.")).toBeVisible();
  await expect(page.getByText(FREE)).toBeVisible();
  await expect(page.getByText("A payment of yours for this is on its way.")).toBeVisible();

  // The page hears of the payment by itself.
  await happen(page, paymentPage, "pay");
  await expect(order.getByText("It renews on")).toBeVisible({ timeout: 15_000 });

  await page.goto("/store");
  const own = part(page, "Your purchases and subscriptions");
  await happen(page, paymentPage, "fail a renewal");
  await page.reload();
  await screenReady(own.getByText("The last payment did not work. You keep"), "the store");
  await look(page, "grace", testInfo);

  await happen(page, paymentPage, "give back");
  await page.reload();
  await expect(own.getByText("so what it gave was taken back.")).toBeVisible();
  await expect(page.getByText(FREE)).toBeVisible();
  await own.getByRole("button", { name: "Cancel the subscription" }).click();
  await page.getByRole("button", { name: "Yes, cancel it" }).click();
  await expect(
    own.getByText("The subscription is cancelled, and nothing more is charged."),
  ).toBeVisible();
  await look(page, "refunded", testInfo);
});
