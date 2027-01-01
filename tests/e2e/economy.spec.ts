import type { Locator, Page, WebSocketRoute } from "@playwright/test";
import { chooseName, expect, nextMinute, signIn, test } from "./fixtures";
import { calmLoadedMap } from "./tour";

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

/**
 * Stands between a page and its game socket, so that a test can keep back what the server sends after the result of a
 * command. Views always come after it, but usually too soon to see what the page shows in between. Call it before the
 * page opens a socket.
 */
async function lateViews(page: Page) {
  const COMMAND_RESULT = 0x22; // How a ServerMessage with a command_result begins: field 4, with a length.
  let answered: (() => void) | undefined;
  let kept: (() => void)[] | undefined;
  await page.routeWebSocket(/\/ws\/matches\//, (socket: WebSocketRoute) => {
    const server = socket.connectToServer();
    server.onMessage((message) => {
      if (kept) {
        kept.push(() => socket.send(message));
        return;
      }
      socket.send(message);
      if (answered && typeof message !== "string" && message[0] === COMMAND_RESULT) {
        kept = [];
        answered();
        answered = undefined;
      }
    });
  });
  return {
    /** Keeps back all that follows the next result. The promise that it returns ends with that result. */
    afterResult: () =>
      new Promise<void>((resolve) => {
        answered = resolve;
      }),
    release() {
      const messages = kept ?? [];
      kept = undefined;
      for (const send of messages) {
        send();
      }
    },
  };
}

async function expectNoSidewaysScroll(panel: Locator) {
  expect(await panel.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
}

test("a player builds a farm and sees its output rise", async ({ page, baseURL }, testInfo) => {
  test.setTimeout(9 * MINUTE);
  const shot = (name: string) => page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  await page.goto("/");
  await signIn(page, "alice");
  await chooseName(page, "Lapulapu");
  const views = await lateViews(page);
  await page.goto(`/match/${await startMatch(page, baseURL ?? "")}`);
  await calmLoadedMap(page);

  await button(page, "Economy").click({ timeout: 30_000 });
  const panel = page.getByRole("region", { name: "Economy" });
  await expect(panel.getByRole("heading", { name: "Economy" })).toBeFocused();
  // Every nation starts with 100, and what the land gives comes on top once a minute is over.
  const timber = panel
    .getByRole("row", { name: /^Timber/ })
    .getByRole("cell")
    .first();
  expect(Number((await timber.innerText()).replaceAll(",", ""))).toBeGreaterThanOrEqual(100);
  await shot("stock-start");
  const transport = panel.getByRole("region", { name: "Transport" });
  await expect(transport).toContainText(/Over land: [\d,.]+ of /);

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
  // A road takes an hour, so the farm behind it waits, however many minutes the steps up to here take.
  await building.selectOption("Road");
  const queue = panel.getByRole("region", { name: "Construction" });
  // Between the answer of the server and the view with the road, the queue must not look as if nothing had been ordered.
  const answered = views.afterResult();
  await button(page, "Add to the queue").click();
  await answered;
  await expect(building).toHaveValue("");
  await expect(queue).toContainText("Road: sent, not yet in the queue.");
  await expect(queue).not.toContainText("Nothing is being built.");
  views.release();
  await expect(button(page, "Cancel Road")).toBeVisible();
  await expect(queue.getByRole("listitem")).toHaveCount(1);
  await building.selectOption("Grain farm");
  await expect(panel).toContainText("Costs 80 ducats and 5 timber and takes 1 minute.");
  await button(page, "Add to the queue").click();
  await expect(queue.getByRole("listitem")).toHaveCount(2);
  await expect(queue.getByRole("listitem").filter({ hasText: "Grain farm" })).toContainText(
    "Waits for its turn.",
  );
  const prospecting = panel.getByRole("region", { name: "Prospecting" });
  await expect(prospecting).toContainText("It costs 100 ducats and takes 1 minute.");
  await shot("provinces-desktop");
  await page.setViewportSize({ width: 390, height: 844 });
  await expectNoSidewaysScroll(panel);
  await queue.scrollIntoViewIfNeeded();
  await shot("queue-phone");

  // The next minute finishes the survey and builds a farm that comes first. So both begin right after a minute
  // has begun, and until they are done the test does only what needs them.
  await nextMinute(page);
  await button(page, "Survey the province").click();
  await expect(button(page, "Cancel survey")).toBeVisible();
  await expect(prospecting.getByRole("heading", { name: "Prospecting" })).toBeFocused();
  await button(page, "Build Grain farm earlier").click();
  await expect(queue.getByRole("listitem").first()).toContainText("Grain farm");
  await prospecting.screenshot({ path: testInfo.outputPath("survey-waiting.png") });
  await button(page, "Cancel Road").click();
  await expect(queue.getByRole("listitem").filter({ hasText: "Road" })).toHaveCount(0);
  await expect(queue.getByRole("heading")).toBeFocused();

  // Built within a minute, it is new for another one, while the harvest is still that of the old farms.
  await expect(queue).toContainText("Nothing is being built.", { timeout: 1.5 * MINUTE });
  const production = panel.getByRole("region", { name: "Production" });
  const fresh = production.getByRole("listitem").filter({ hasText: "New. It starts work" });
  await expect(fresh).toHaveCount(1);
  await expect(fresh).toContainText("Grain farm");
  await button(page, "Stock").click();
  const before = await harvest(panel);
  await expectNoSidewaysScroll(panel);
  await shot("stock-phone");
  await button(page, "Provinces").click();
  await expect(prospecting).toContainText("The province has been surveyed.");
  await prospecting.screenshot({ path: testInfo.outputPath("survey-done-phone.png") });
  await panel.evaluate((element) => element.scrollTo(0, 0));
  await shot("production-phone");
  await button(page, "Stock").click();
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
  await writeRule(page, views);
  await moveCapital(page, views, (name) => testInfo.outputPath(name));
  await button(page, "Economy").press("Enter");
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(button(page, "Economy")).toBeFocused();
});

/** Adds a standing order by hand. The server says what it would do before and after it is saved. */
async function writeRule(page: Page, views: Awaited<ReturnType<typeof lateViews>>) {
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
  // Between the answer of the server and the view with the rule, the page must not look as if nothing was saved.
  const answered = views.afterResult();
  await button(page, "Add the rule").click();
  await answered;
  await button(page, "Rules").click();
  await expect(panel).toContainText("Your new rule has been sent.");
  await expect(panel.getByRole("listitem")).toHaveCount(0);
  views.release();
  const entry = panel.getByRole("listitem").filter({ hasText: words });
  await expect(entry).toContainText(words);
  await expect(entry).toContainText(does);
  await expect(panel.getByRole("listitem")).toHaveCount(1);
  await page.keyboard.press("Escape");
}

/** Moves the capital to another province, after a move that is cancelled. */
async function moveCapital(
  page: Page,
  views: Awaited<ReturnType<typeof lateViews>>,
  path: (name: string) => string,
) {
  await button(page, "Economy").click();
  await button(page, "Provinces").click();
  const panel = page.getByRole("region", { name: "Economy" });
  const capital = panel.getByRole("region", { name: "Capital", exact: true });
  const production = panel.getByRole("region", { name: "Production" });
  const province = panel.getByLabel("Province");
  const start = button(page, "Move the capital here");
  let old = "";
  let next = "";
  for (const { value } of await options(province)) {
    await province.selectOption(value);
    await expect(capital).toBeVisible();
    if ((await start.count()) > 0) {
      next = value;
    } else {
      old = value;
    }
  }
  expect([old, next]).not.toContain("");
  await province.selectOption(next);
  await expect(capital).toContainText("It costs 500 ducats and takes 1 minute.");
  await capital.screenshot({ path: path("capital-offered.png") });

  // The next minute ends a move, so it begins right after a minute has begun. Between the answer of the server and the
  // view with the move, the page must not look as if nothing had been ordered.
  await nextMinute(page);
  const answered = views.afterResult();
  await start.click();
  await answered;
  await expect(capital).toContainText("Sent…");
  views.release();
  await expect(capital).toContainText("The capital is moving here: 0 of 1 min done.");
  await capital.screenshot({ path: path("capital-moving.png") });
  await button(page, "Cancel the move").click();
  await expect(start).toBeVisible();
  await start.click();
  await expect(button(page, "Cancel the move")).toBeVisible();
  await expect(capital).toContainText("This is the capital of your nation.", {
    timeout: 1.5 * MINUTE,
  });
  await expect(production).toContainText("The capital: its goods need no transport.");
  await province.selectOption(old);
  await expect(start).toBeVisible();
  await expect(production).not.toContainText("The capital: its goods need no transport.");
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
