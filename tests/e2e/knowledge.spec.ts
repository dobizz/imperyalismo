import type { Locator, Page } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";
import { call } from "./players";
import { calmLoadedMap } from "./tour";

// Research moves once a minute. The player gets any nation, so the test takes whatever that one can
// research and steal.

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });

test.use({ actionTimeout: PATIENCE });

async function expectNoSidewaysScroll(panel: Locator) {
  expect(await panel.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
}

/** Chooses the first branch with a technology that can be queued now, and returns that entry. */
async function queueable(panel: Locator): Promise<Locator> {
  const branch = panel.getByLabel("Branch");
  await expect(branch).toBeVisible({ timeout: PATIENCE });
  const entry = panel
    .getByRole("region", { name: "All technologies" })
    .getByRole("listitem")
    .filter({ hasText: "Can be queued" })
    .first();
  for (const value of await branch
    .locator("option")
    .evaluateAll((all) => all.map((option) => (option as HTMLOptionElement).value))) {
    await branch.selectOption(value);
    if ((await entry.count()) > 0) {
      break;
    }
  }
  return entry;
}

test("a player researches a technology and sends a spy to steal one", async ({
  page,
  baseURL,
}, testInfo) => {
  test.setTimeout(4 * 60 * SECOND);
  const origin = baseURL ?? "";
  // A small screen, because without a graphics card a large map slows down every step.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  await signIn(page, "alice");
  await chooseName(page, "Lapulapu");
  const { id } = await call(page, origin, "post", "/api/matches", {
    name: "Knowing",
    duration_days: 7,
    max_seats: 3,
    private: true,
    bots: ["easy", "easy"],
  });
  await call(page, origin, "post", `/api/matches/${id}/start`);
  await page.goto(`/match/${id}`);
  await calmLoadedMap(page);

  await button(page, "Knowledge").click({ timeout: PATIENCE });
  const panel = page.getByRole("region", { name: "Knowledge" });
  await expect(panel.getByRole("heading", { name: "Knowledge" })).toBeFocused();
  await expect(panel).toContainText("It is the year 150", { timeout: PATIENCE });
  const shot = async (name: string, scheme: "light" | "dark", width: number) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.setViewportSize({ width, height: width > 400 ? 800 : 844 });
    await expectNoSidewaysScroll(panel);
    await page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  };

  const entry = await queueable(panel);
  const name = await entry.getByRole("heading").innerText();
  await entry.scrollIntoViewIfNeeded();
  await shot("tree-phone-light", "light", 390);
  await button(page, `Queue ${name}`).click();
  const queue = panel.getByRole("region", { name: "Research queue" });
  await expect(queue.getByRole("listitem")).toContainText("Work goes on.", { timeout: PATIENCE });
  await queue.scrollIntoViewIfNeeded();
  await shot("queue-phone-dark", "dark", 390);
  await shot("queue-desktop-light", "light", 1280);
  await page.setViewportSize({ width: 390, height: 844 });

  await button(page, "Spies").click();
  const spies = panel.getByRole("region", { name: "Your spies" });
  await button(page, "Hire a spy for 200 ducats").click();
  await expect(spies.getByRole("listitem")).toContainText("Idle", { timeout: PATIENCE });
  await button(page, "Send spy 1").click();
  const form = panel.getByRole("region", { name: "Plan a mission" });
  await expect(form.getByLabel("Mission")).toBeFocused();
  await form.getByLabel("Mission").selectOption("Steal a technology");
  await form.getByLabel("Nation").selectOption({ index: 1 });
  await form.getByLabel("Technology").selectOption({ index: 1 });
  await expect(form).toContainText("150 ducats");
  await expect(form).toContainText("at least 25%");
  await form.getByRole("button", { name: "Send on the mission" }).scrollIntoViewIfNeeded();
  await shot("mission-phone-dark", "dark", 390);
  await shot("mission-desktop-light", "light", 1280);
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Send on the mission").click();
  await expect(spies.getByRole("listitem")).toContainText(/Stealing .+ from .+, .+ left/, {
    timeout: PATIENCE,
  });
  await button(page, "Recall spy 1").click();
  await expect(button(page, "No, keep as it is")).toBeFocused();
  await spies.scrollIntoViewIfNeeded();
  await shot("recall-phone-light", "light", 390);
  await button(page, "No, keep as it is").click();
  await shot("spies-desktop-dark", "dark", 1280);
  await page.setViewportSize({ width: 390, height: 844 });

  // The next minute of the match brings the first work.
  await button(page, "Technologies").click();
  await expect(queue.getByRole("listitem")).toContainText(/left of/, {
    timeout: 90 * SECOND,
  });
  await queue.scrollIntoViewIfNeeded();
  await shot("progress-phone-light", "light", 390);
  await shot("progress-desktop-dark", "dark", 1280);
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(button(page, "Knowledge")).toBeFocused();
  await page.screenshot({ path: testInfo.outputPath("match-bar.png") });
});
