import { expect, test } from "./fixtures";
import { another, call, player, shorten } from "./players";
import { calmLoadedMap } from "./tour";

// The time of a match runs out, and both players read the results.

const SECOND = 1000;
const PATIENCE = 60 * SECOND;
/** Longer than the patience with a page, so that a slow one still sees the match before it ends. */
const LENGTH = 90 * SECOND;

test.use({ actionTimeout: PATIENCE });
const patiently = expect.configure({ timeout: PATIENCE });

test("a match ends when its time is up and shows the results", async ({
  page: carol,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(300 * SECOND);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const bob = other.page;
  await carol.setViewportSize({ width: 390, height: 844 });
  await player(carol, "carol", "Sulayman");
  await player(bob, "bob", "Humabon");
  const { id } = await call(carol, baseURL, "post", "/api/matches", {
    name: "Against the clock",
    duration_days: 7,
    max_seats: 3,
    bots: ["easy"],
  });
  await call(bob, baseURL, "post", `/api/matches/${id}/join`);
  await call(carol, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(bob, baseURL, "put", `/api/matches/${id}/nation`, { nation: "japan" });
  shorten(id, (LENGTH / SECOND) * 5);
  await call(carol, baseURL, "post", `/api/matches/${id}/start`);

  // Nobody learns anything before the end.
  const status = async () => (await (await bob.request.get(`/api/matches/${id}`)).json()).status;
  await expect.poll(status, { timeout: PATIENCE }).toBe("running");
  const early = await bob.request.get(`/api/matches/${id}/results`);
  expect(early.status()).toBe(409);
  expect(await early.json()).toEqual({ error: "no_results" });

  await Promise.all([carol.goto(`/match/${id}`), bob.goto(`/match/${id}`)]);
  await patiently(bob.getByRole("button", { name: "Resign…" })).toBeVisible();
  await Promise.all([calmLoadedMap(carol), calmLoadedMap(bob)]);
  for (const page of [carol, bob]) {
    await expect(page.getByText("The time of the match was up")).toBeVisible({
      timeout: LENGTH + PATIENCE,
    });
    await page.getByRole("link", { name: "Results" }).click();
    await patiently(
      page.getByRole("heading", { name: "Results of Against the clock" }),
    ).toBeVisible();
    await expect(page.getByText(/ has won, led by /)).toBeVisible();
    const table = page.getByRole("region", { name: "Ranking, table" });
    await expect(table.getByRole("row")).toHaveCount(4);
    await expect(table.getByRole("row", { name: "(you)" })).toHaveCount(1);
    await expect(table.getByText("Winner")).toHaveCount(1);
    // The match was over before its first day was, so there is no chart.
    await expect(page.getByRole("heading", { name: "Total score by day" })).toHaveCount(0);
  }
  // On a phone only the table scrolls to the side, not the page.
  const wide = await carol.evaluate(() => document.documentElement.scrollWidth);
  expect(wide).toBeLessThanOrEqual(390);
  await carol.screenshot({ path: testInfo.outputPath("results-small.png"), fullPage: true });
  await bob.screenshot({ path: testInfo.outputPath("results.png"), fullPage: true });

  await carol.getByRole("link", { name: "All matches" }).click();
  await carol.getByRole("link", { name: "Results: Against the clock" }).click();
  await patiently(
    carol.getByRole("heading", { name: "Results of Against the clock" }),
  ).toBeVisible();
  await other.close();
});
