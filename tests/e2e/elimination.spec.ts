import { expect, test } from "./fixtures";
import { another, call, player } from "./players";

// Two players, each in a browser of their own. One resigns, so the other is the last nation standing.

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

test.use({ actionTimeout: PATIENCE });
const patiently = expect.configure({ timeout: PATIENCE });

test("a player resigns and the last nation standing wins", async ({
  page: carol,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(180 * SECOND);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const bob = other.page;
  await carol.setViewportSize({ width: 390, height: 844 });
  await player(carol, "carol", "Sulayman");
  await player(bob, "bob", "Humabon");
  const { id } = await call(carol, baseURL, "post", "/api/matches", {
    name: "Last one standing",
    duration_days: 7,
    max_seats: 2,
  });
  await call(bob, baseURL, "post", `/api/matches/${id}/join`);
  await call(carol, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(bob, baseURL, "put", `/api/matches/${id}/nation`, { nation: "japan" });
  await call(carol, baseURL, "post", `/api/matches/${id}/start`);
  await Promise.all([carol.goto(`/match/${id}`), bob.goto(`/match/${id}`)]);
  await patiently(bob.getByRole("button", { name: "Resign…" })).toBeVisible();

  // Enter in the question keeps the match.
  await carol.getByRole("button", { name: "Resign…" }).click();
  await expect(carol.getByRole("button", { name: "Keep playing" })).toBeFocused();
  await carol.screenshot({ path: testInfo.outputPath("question-small.png") });
  await carol.keyboard.press("Enter");
  await expect(carol.getByRole("alertdialog")).toHaveCount(0);

  await carol.getByRole("button", { name: "Resign…" }).click();
  await carol.getByRole("button", { name: "Yes, resign" }).click();
  await patiently(carol.getByRole("heading", { name: "You have lost" })).toBeVisible();
  await expect(carol.getByText("You resigned.")).toBeVisible();
  await patiently(carol.getByText(/Japan.* has won\./)).toBeVisible();
  await expect(carol.locator("canvas")).toHaveCount(0);
  await carol.screenshot({ path: testInfo.outputPath("lost-small.png") });
  await patiently(bob.getByRole("heading", { name: "You have won" })).toBeVisible();

  // The same after a reload, and nobody gets back in.
  await carol.reload();
  await patiently(carol.getByRole("heading", { name: "You have lost" })).toBeVisible();
  await expect(carol.getByText("You resigned.")).toBeVisible();
  for (const [path, body] of [
    ["join", { data: {} }],
    ["ticket", {}],
  ] as const) {
    const headers = { Origin: baseURL };
    const refused = await carol.request.post(`/api/matches/${id}/${path}`, { headers, ...body });
    expect(refused.status()).toBe(409);
    expect(await refused.json()).toEqual({ error: "eliminated" });
  }
  await bob.getByRole("link", { name: "Players" }).click();
  await expect(bob.getByRole("listitem").filter({ hasText: "Humabon" })).toContainText("Has won");
  await expect(bob.getByRole("listitem").filter({ hasText: "Sulayman" })).toContainText("Has lost");
  await other.close();
});
