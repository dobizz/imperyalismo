import type { Locator, Page } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";

// The economy moves once a minute, and the server of this test builds a farm in one of them.
const MINUTE = 60_000;

const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });

/** Starts a match against a bot. How players do that on the screen is what lobby.spec.ts tests. */
async function startMatch(page: Page, origin: string): Promise<string> {
  const post = async (path: string, data: object) => {
    const response = await page.request.post(path, { data, headers: { Origin: origin } });
    expect(response.ok(), await response.text()).toBe(true);
    return response.json();
  };
  const { id } = await post("/api/matches", {
    name: "Farming",
    duration_days: 7,
    max_seats: 2,
    private: true,
    bots: ["easy"],
  });
  await post(`/api/matches/${id}/start`, {});
  return id;
}

/** What the land gave of grain in the last minute, or nothing before the first minute is over. */
async function harvest(panel: Locator): Promise<number> {
  const row = panel.getByRole("row", { name: /^Grain/ });
  const text = await row.innerText();
  return Number(/Taken from the land \+([\d,.]+)/.exec(text)?.[1]?.replaceAll(",", "") ?? 0);
}

async function expectNoSidewaysScroll(panel: Locator) {
  expect(await panel.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
}

test("a player builds a farm and sees its output rise", async ({ page, baseURL }, testInfo) => {
  test.setTimeout(4.5 * MINUTE);
  const shot = (name: string) => page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  await page.goto("/");
  await signIn(page, "alice");
  await chooseName(page, "Lapulapu");
  await page.goto(`/match/${await startMatch(page, baseURL ?? "")}`);

  await button(page, "Economy").click({ timeout: 30_000 });
  const panel = page.getByRole("region", { name: "Economy" });
  await expect(panel.getByRole("heading", { name: "Economy" })).toBeFocused();
  await expect(panel.getByRole("row", { name: /^Timber/ })).toContainText("100");
  await shot("stock-start");
  const transport = panel.getByRole("region", { name: "Transport" });
  await expect(transport).toContainText("Over land: 0 of ");

  // The first province with land for a grain farm. Every nation has one.
  await button(page, "Provinces").click();
  const province = panel.getByLabel("Province");
  const building = panel.getByLabel("New building");
  for (const { value } of await options(province)) {
    await province.selectOption(value);
    if ((await options(building)).some(({ text }) => text === "Grain farm")) {
      break;
    }
  }
  await building.selectOption("Grain farm");
  await expect(panel).toContainText("Costs 80 ducats and 5 timber and takes 1 minute.");
  const queue = panel.getByRole("region", { name: "Construction" });
  await button(page, "Add to the queue").click();
  await expect(queue.getByRole("listitem")).toHaveCount(1);
  await expect(button(page, "Cancel Grain farm")).toBeVisible();

  // A second order waits for its turn, comes first, and is cancelled again.
  await building.selectOption("Road");
  await button(page, "Add to the queue").click();
  await expect(queue.getByRole("listitem").filter({ hasText: "Road" })).toContainText(
    "Waits for its turn.",
  );
  // The province is surveyed too, which is done within the same minute.
  const prospecting = panel.getByRole("region", { name: "Prospecting" });
  await expect(prospecting).toContainText("It costs 100 ducats and takes 1 minute.");
  await button(page, "Survey the province").click();
  await expect(button(page, "Cancel survey")).toBeVisible();
  await expect(prospecting.getByRole("heading", { name: "Prospecting" })).toBeFocused();
  await prospecting.screenshot({ path: testInfo.outputPath("survey-waiting.png") });
  await shot("provinces-desktop");
  await page.setViewportSize({ width: 390, height: 844 });
  await expectNoSidewaysScroll(panel);
  await queue.scrollIntoViewIfNeeded();
  await shot("queue-phone");
  await button(page, "Build Road earlier").click();
  await expect(queue.getByRole("listitem").first()).toContainText("Road");
  await button(page, "Cancel Road").click();
  await expect(queue.getByRole("listitem")).toHaveCount(1);
  await expect(queue.getByRole("heading")).toBeFocused();

  // Built within a minute, it is new for another one, while the harvest is still that of the old farms.
  await expect(queue).toContainText("Nothing is being built.", { timeout: 1.5 * MINUTE });
  const production = panel.getByRole("region", { name: "Production" });
  const fresh = production.getByRole("listitem").filter({ hasText: "New. It starts work" });
  await expect(fresh).toHaveCount(1);
  await expect(fresh).toContainText("Grain farm");
  await expect(prospecting).toContainText("The province has been surveyed.");
  await prospecting.screenshot({ path: testInfo.outputPath("survey-done-phone.png") });
  await panel.evaluate((element) => element.scrollTo(0, 0));
  await shot("production-phone");
  await button(page, "Stock").click();
  await expectNoSidewaysScroll(panel);
  const before = await harvest(panel);
  await shot("stock-phone");
  await expect.poll(() => harvest(panel), { timeout: 1.5 * MINUTE }).toBeGreaterThan(before);
  const gain = (await harvest(panel)) - before;
  await button(page, "Provinces").click();
  await expect(fresh).toHaveCount(0);
  const farm = production.getByRole("listitem").last();
  await expect(farm).toContainText(
    /Made [\d.]+ grain in the last minute \(100% of full output\)\./,
  );
  // A farm makes 5, and more for a nation whose technologies help it. The player gets any nation.
  const made = Number(/Made ([\d.]+) grain/.exec(await farm.innerText())?.[1]);
  expect(made).toBeGreaterThanOrEqual(5);
  expect(gain).toBeCloseTo(made, 2);

  await button(page, "Budget").click();
  await expect(panel).toContainText("Solvent");
  await expect(panel.getByRole("list")).toContainText("Taxes +");
  await expectNoSidewaysScroll(panel);
  await shot("budget-phone");
  await page.setViewportSize({ width: 1280, height: 720 });
  await button(page, "Provinces").click();
  await expect(production).toContainText(/Connected to the capital|The capital:/);
  await shot("connection-desktop");
  await button(page, "Stock").click();
  await expect(transport).toContainText(/Over land: [\d,.]+ of [1-9]/);
  await shot("stock-desktop");
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await writeRule(page);
  await button(page, "Economy").press("Enter");
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(button(page, "Economy")).toBeFocused();
});

/** Adds a standing order by hand. The server says what it would do before and after it is saved. */
async function writeRule(page: Page) {
  await button(page, "Standing orders").click();
  const panel = page.getByRole("region", { name: "Standing orders" });
  await button(page, "Write a new rule").click();
  await panel.getByLabel("What should it do?").selectOption("sell");
  await panel.getByLabel("Good", { exact: true }).selectOption("timber");
  await panel.getByLabel("Most in one offer").fill("2");
  await panel.getByLabel(/^Price/).fill("9000");
  await panel.getByLabel("While the stock is over").fill("0");
  const words = "Sell up to 2 timber at 9,000 ducats or more each, while there is any.";
  const does =
    "Now: It would offer to sell 2 timber at 9,000 ducats each. That sets aside 2 timber.";
  const rule = panel.getByRole("region", { name: "The rule" });
  await expect(rule).toContainText(words);
  await expect(rule).toContainText(does);
  await button(page, "Add the rule").click();
  const entry = panel.getByRole("listitem");
  await expect(entry).toContainText(words);
  await expect(entry).toContainText(does);
  await page.keyboard.press("Escape");
}

async function options(select: Locator): Promise<{ value: string; text: string }[]> {
  return select.locator("option").evaluateAll((all) =>
    all.map((option) => ({
      value: (option as HTMLOptionElement).value,
      text: (option as HTMLOptionElement).text,
    })),
  );
}
