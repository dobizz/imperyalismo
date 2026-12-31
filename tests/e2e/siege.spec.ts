import type { Page } from "@playwright/test";
import { hexCentre } from "../../web/src/game/hex";
import { expect, nextMinute, test } from "./fixtures";
import { another, call, player } from "./players";
import { calmLoadedMap } from "./tour";

// Portugal trains archers in the Algarve, declares war on Castile and Aragon and takes Seville, two hexes
// away. It does all of that on the screen. The server of this test trains, marches and besieges fast, see
// quickContent.ts.

const SECOND = 1000;
/** Two browsers draw maps at once, which a busy machine does slowly. */
const PATIENCE = 30 * SECOND;
/** The zoom at which a match starts. */
const ZOOM = 0.75;
/** The towns, see content/map/land.yaml. */
const LAGOS = { column: 160, row: 44 };
const SEVILLE = { column: 162, row: 45 };
const PLACE = "Kingdom of Seville";

const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });

test("a player besieges and takes a town of another, and both see it", async ({
  page,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(360 * SECOND);
  const baseURL = url ?? "";
  const defender = await another(browser, baseURL);
  const other = defender.page;
  await other.setViewportSize({ width: 800, height: 600 }); // One screen is small.
  const shot = async (name: string) => {
    await page.screenshot({ path: testInfo.outputPath(`${name}-attacker.png`) });
    await other.screenshot({ path: testInfo.outputPath(`${name}-defender.png`) });
  };
  await player(page, "alice", "Lapulapu");
  await player(other, "bob", "Humabon");
  const { id } = await call(page, baseURL, "post", "/api/matches", {
    name: "Besieging",
    duration_days: 7,
    max_seats: 2,
  });
  await call(other, baseURL, "post", `/api/matches/${id}/join`);
  await call(page, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(other, baseURL, "put", `/api/matches/${id}/nation`, { nation: "castile_and_aragon" });
  await call(page, baseURL, "post", `/api/matches/${id}/start`);
  await Promise.all([page.goto(`/match/${id}`), other.goto(`/match/${id}`)]);
  // Only the attacker uses the map itself, and only until war is declared.
  await calmLoadedMap(other);

  // Recruitment, in the page of the province.
  await button(page, "Economy").click({ timeout: PATIENCE });
  await button(page, "Provinces").click();
  const panel = page.getByRole("region", { name: "Economy" });
  await panel.getByLabel("Province").selectOption("lagos_algarve");
  const training = panel.getByRole("region", { name: "Units in training" });
  await training.getByLabel("New unit").selectOption("archers");
  await expect(training).toContainText("Costs 50 ducats");
  await nextMinute(page); // The next one ends the training.
  await button(page, "Train").click();
  await expect(button(page, "Cancel Archers")).toBeVisible();
  await training.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("training.png") });
  await expect(training).toContainText("No unit is being trained.", { timeout: 90 * SECOND });
  await button(page, "Close").click();

  // The new unit stands in the middle of the screen. War is declared on who owns the town beside it.
  await button(page, "Next army").click();
  await expect(page.getByText("1 unit selected")).toBeVisible();
  const units = page.getByRole("region", { name: "Units" });
  await expect(units).toContainText("Archers");
  await page.screenshot({ path: testInfo.outputPath("unit.png") });
  const screen = page.viewportSize() ?? { width: 0, height: 0 };
  const [from, to] = [LAGOS, SEVILLE].map(({ column, row }) => hexCentre(column, row));
  await page.mouse.click(
    screen.width / 2 + ((to?.x ?? 0) - (from?.x ?? 0)) * ZOOM,
    screen.height / 2 + ((to?.y ?? 0) - (from?.y ?? 0)) * ZOOM,
  );
  await expect(units).toContainText(PLACE);
  await button(page, /^Declare war on .*Castile/).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("You have no cause for this war");
  await calmLoadedMap(page);
  await page.screenshot({ path: testInfo.outputPath("war-dialog.png") });
  await dialog.getByRole("button", { name: "Declare war" }).click();
  await expect(units).toContainText("You are at war with", { timeout: PATIENCE });
  const alerts = other.getByRole("region", { name: "Alerts" });
  await expect(alerts).toContainText("(Portugal) has declared war on you.", { timeout: PATIENCE });

  // The defender has the page of the province open before the siege, which lasts less than a minute.
  await button(other, "Economy").click();
  await button(other, "Provinces").click();
  await other
    .getByRole("region", { name: "Economy" })
    .getByLabel("Province")
    .selectOption("seville");

  // The march, with the keyboard only.
  await page.keyboard.press("n");
  await page.keyboard.press("f");
  const list = page.getByLabel("Or from a list");
  const choice = list.locator("option", { hasText: PLACE });
  await list.focus();
  await list.selectOption(await choice.getAttribute("value"));
  await page.keyboard.press("Tab");
  await expect(button(page, "Go")).toBeFocused();
  await page.keyboard.press("Enter");

  // Both see the siege and its time, on the screen and in the page of the province. All at once, because
  // the town falls soon.
  const falls = /The town falls in \d+ s if nothing changes/;
  const besieged = new RegExp(`${PLACE}\\..*${falls.source}`);
  const sieges = (who: Page) =>
    who.getByRole("region", { name: "Sieges, occupations and blockades" });
  const province = other.getByRole("region", { name: "Siege", exact: true });
  await Promise.all([
    expect(sieges(page)).toContainText(besieged, { timeout: PATIENCE }),
    expect(sieges(other)).toContainText(besieged, { timeout: PATIENCE }),
    expect(province).toContainText(falls, { timeout: PATIENCE }),
    expect(alerts).toContainText(`(Portugal) besieges ${PLACE}.`, { timeout: PATIENCE }),
  ]);
  await other.screenshot({ path: testInfo.outputPath("province-defender.png") });
  await button(other, "Close").click();
  await alerts.getByRole("button", { name: /^(?!Dismiss).* besieges / }).click();
  await button(page, "Supply").click();
  await shot("siege");

  await expect(alerts).toContainText(`${PLACE}: the town has fallen to`, {
    timeout: 60 * SECOND + PATIENCE,
  });
  await expect(page.getByRole("region", { name: "Alerts" })).toContainText(
    `${PLACE}: the town has fallen to you.`,
    { timeout: PATIENCE },
  );
  await expect(page.getByText(/^The province becomes yours in 4[78] h/)).toBeVisible();
  await expect(other.getByText(/^You lose the province in 4[78] h/)).toBeVisible();
  await shot("fallen");
  await defender.close();
});
