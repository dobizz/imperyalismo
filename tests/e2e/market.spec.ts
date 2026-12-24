import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { another, call, player } from "./players";

// Portugal sells timber and Japan buys it, each in a browser of its own. A bot has the third nation. The
// market trades once a minute.

const SECOND = 1000;
/** Two browsers draw maps at once, which a busy machine does slowly. */
const PATIENCE = 30 * SECOND;
const MINUTE = 60 * SECOND;
const QUANTITY = 50;
/** So much that taxes and upkeep are small beside it. */
const PRICE = 8;

const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });
const market = (page: Page) => page.getByRole("region", { name: "Market" });

// A step that cannot work fails soon, and not when the time for the whole test is over.
test.use({ actionTimeout: PATIENCE });

/** What the form says that the nation has: money for an offer to buy, or else the good. */
async function has(page: Page, side: "Buy" | "Sell"): Promise<number> {
  await button(page, "New offer").click();
  await market(page).getByLabel(side, { exact: true }).check();
  await market(page).getByLabel("Good", { exact: true }).selectOption("timber");
  const line = market(page).getByText(/^You have /);
  return Number(/[\d,.]*\d/.exec(await line.innerText())?.[0].replaceAll(",", ""));
}

async function expectNoSidewaysScroll(panel: Locator) {
  expect(await panel.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
}

test("two players trade, and both see what became of it", async ({
  page: seller,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(4 * MINUTE);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const buyer = other.page;
  // Small screens, because without a graphics card a large map slows down every step.
  for (const [page, colorScheme] of [
    [seller, "dark"],
    [buyer, "light"],
  ] as const) {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.emulateMedia({ colorScheme });
  }
  const shot = async (page: Page, name: string) => {
    await expectNoSidewaysScroll(market(page));
    await page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  };
  await player(seller, "alice", "Lapulapu");
  await player(buyer, "bob", "Humabon");
  const { id } = await call(seller, baseURL, "post", "/api/matches", {
    name: "Trading",
    duration_days: 7,
    max_seats: 3,
    bots: ["easy"],
  });
  await call(buyer, baseURL, "post", `/api/matches/${id}/join`);
  await call(seller, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(buyer, baseURL, "put", `/api/matches/${id}/nation`, { nation: "japan" });
  await call(seller, baseURL, "post", `/api/matches/${id}/start`);
  for (const page of [seller, buyer]) {
    await page.goto(`/match/${id}`);
    await button(page, "Market").click({ timeout: PATIENCE });
    await expect(market(page).getByRole("heading", { name: "Market" })).toBeFocused();
  }

  // The seller posts an offer for the bot alone, changes it, and then one for everybody.
  const own = market(seller).getByRole("region", { name: "Your offers" });
  const timber = await has(seller, "Sell");
  expect(timber).toBeGreaterThan(QUANTITY);
  await market(seller).getByLabel("Quantity").fill("3");
  await market(seller)
    .getByLabel(/^Price/)
    .fill("1.5");
  await market(seller).getByLabel("Only nations that I choose").check();
  const partners = market(seller).getByRole("group", { name: "Partners" }).getByRole("checkbox");
  await expect(partners).toHaveCount(2);
  for (const partner of await partners.all()) {
    if (!(await partner.evaluate((box) => box.closest("label")?.textContent?.includes("Japan")))) {
      await partner.check();
    }
  }
  await shot(seller, "new-offer");
  await button(seller, "Post offer").click();
  await expect(own.getByRole("listitem")).toContainText("3 left, for at least 1.5 ducats each.");
  await expect(own.getByRole("listitem")).toContainText("Only for");
  await button(seller, "Edit Sell timber at 1.5").click();
  await expect(market(seller).getByRole("heading", { name: "Change an offer" })).toBeFocused();
  await market(seller)
    .getByLabel(/^Price/)
    .fill("1.75");
  await button(seller, "Save changes").click();
  await expect(own.getByRole("listitem")).toContainText("at least 1.75 ducats");

  await has(seller, "Sell");
  await market(seller).getByLabel("Quantity").fill(String(QUANTITY));
  await market(seller)
    .getByLabel(/^Price/)
    .fill(String(PRICE));
  await button(seller, "Post offer").click();
  await expect(own.getByRole("listitem")).toHaveCount(2);
  await shot(seller, "your-offers");

  // The buyer sees the second one only, and takes it at the price that the screen suggests.
  const money = await has(buyer, "Buy");
  await button(buyer, "Offers").click();
  await market(buyer).getByLabel("Partner").selectOption("portugal");
  await market(buyer).getByLabel("Good", { exact: true }).selectOption("timber");
  const offers = market(buyer).getByRole("table", { name: "Timber for sale" });
  await expect(offers.getByRole("row")).toHaveCount(2); // One is the head.
  await expect(offers.getByRole("row", { name: /Portugal/ })).toContainText(String(QUANTITY));
  await shot(buyer, "offers");
  // Read before the trade, which cannot come before the offer to buy.
  const earned = await has(seller, "Buy");
  const kept = await has(seller, "Sell");
  expect(kept).toBeLessThanOrEqual(timber - QUANTITY + 20);
  await offers.getByRole("button", { name: /^Buy Timber/ }).click();
  await expect(market(buyer).getByRole("heading", { name: "New offer" })).toBeFocused();
  const limit = Number(
    await market(buyer)
      .getByLabel(/^Price/)
      .inputValue(),
  );
  expect(limit).toBeGreaterThan(PRICE); // The tariff is on top.
  await button(buyer, "Post offer").click();
  await expect(
    market(buyer).getByRole("heading", { name: "Your offers", exact: true }),
  ).toBeFocused();

  // The next minute brings the trade.
  const cargo = market(buyer).getByRole("region", { name: "Cargo" });
  await expect(cargo.getByRole("listitem")).toContainText(`${QUANTITY} timber`, {
    timeout: 1.5 * MINUTE,
  });
  await expect(cargo.getByRole("listitem")).toContainText(/From .*Portugal.*, arrives in .*min\./);
  await expect(market(buyer)).toContainText("Your nation has no open offers.");
  await shot(buyer, "cargo");
  const worth = QUANTITY * PRICE;
  expect(await has(buyer, "Buy")).toBeLessThan(money - worth / 2);
  await button(seller, "Your offers").click();
  await expect(own.getByRole("listitem")).toHaveCount(1);
  await expect(own.getByRole("listitem")).toContainText("Only for");
  expect(await has(seller, "Buy")).toBeGreaterThan(earned + worth / 2);
  expect(await has(seller, "Sell")).toBeLessThan(timber - QUANTITY / 2);

  // Both see the price, which is at the limit of the buyer because that was just enough.
  for (const page of [seller, buyer]) {
    await button(page, "Prices").click();
    await market(page).getByLabel("Good", { exact: true }).selectOption("timber");
    await expect(market(page).getByRole("img", { name: /Timber/ })).toBeVisible();
    const row = market(page).getByRole("row", { name: /^This hour/ });
    await expect(row).toContainText(String(QUANTITY));
    expect(Number(await row.getByRole("cell").first().innerText())).toBeCloseTo(limit, 2);
  }
  await shot(buyer, "prices");

  // The offer that nobody took goes back.
  await button(seller, "Your offers").click();
  await button(seller, "Cancel Sell timber at 1.75").click();
  await expect(market(seller)).toContainText("Your nation has no open offers.");
  await expect(own.getByRole("heading", { name: "Your offers" })).toBeFocused();

  // On a large screen the panel is beside the map.
  await seller.setViewportSize({ width: 1280, height: 720 });
  await shot(seller, "desktop");
  await seller.keyboard.press("Escape");
  await expect(market(seller)).toHaveCount(0);
  await expect(button(seller, "Market")).toBeFocused();
  await other.close();
});
