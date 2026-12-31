import { expect, nationsByLength, paintedBoxes, test } from "./fixtures";
import { call, player } from "./players";
import { calmLoadedMap } from "./tour";

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

test.use({ actionTimeout: PATIENCE });

// The event is invented, see quickContent.ts: it asks a nation that has spent its money.
test("a player reads a historical event, decides, and finds it among the past ones", async ({
  page,
  baseURL,
}, testInfo) => {
  test.setTimeout(4 * 60 * SECOND);
  const origin = baseURL ?? "";
  await page.setViewportSize({ width: 390, height: 844 });
  // Not alice, who is in as many matches of the other tests as a player may be.
  await player(page, "carol", "Sulayman");
  const { id } = await call(page, origin, "post", "/api/matches", {
    name: "Remembering",
    duration_days: 7,
    max_seats: 3,
    private: true,
    bots: ["easy", "easy"],
  });
  // Chosen, so that the match bar needs the same room every time, and the longest, so that it needs the most.
  const [{ key: nation }] = await nationsByLength(page);
  await call(page, origin, "put", `/api/matches/${id}/nation`, { nation });
  await call(page, origin, "post", `/api/matches/${id}/start`);
  await page.goto(`/match/${id}`);
  await calmLoadedMap(page);
  const button = (name: string) => page.getByRole("button", { name, exact: true });

  await button("Knowledge").click({ timeout: PATIENCE });
  await button("Spies").click();
  const spies = page.getByRole("region", { name: "Your spies" });
  for (let hired = 1; hired <= 4; hired++) {
    await button("Hire a spy for 200 ducats").click();
    await expect(spies.getByRole("listitem")).toHaveCount(hired, { timeout: PATIENCE });
  }
  await page.keyboard.press("Escape");

  await expect(page.getByRole("region", { name: "Alerts" })).toContainText(
    "An event of history waits for your decision.",
    { timeout: 90 * SECOND },
  );
  await button("History (1), waiting for you").click();
  const panel = page.getByRole("region", { name: "History", exact: true });
  await expect(panel.getByRole("heading", { name: "History" })).toBeFocused();
  const event = panel.getByRole("region", { name: "An empty treasury" });
  await expect(event).toContainText("What will the court do?");
  await expect(event).toContainText("After that, “Wait” applies by itself.");
  await event.getByText("Sources").click();
  await expect(event.getByText("Invented for a test")).toBeVisible();
  await expect(event.getByRole("button", { name: "Decide" })).toBeDisabled();
  for (const [name, colorScheme, width] of [
    ["phone-dark", "dark", 390],
    ["desktop-light", "light", 1280],
    ["wide-light", "light", 1920],
  ] as const) {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize({ width, height: 844 });
    expect(await panel.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
    // The panel begins below the match bar, which has one button more now.
    const boxes = await paintedBoxes(page);
    expect(boxes.bar.bottom).toBeLessThanOrEqual(boxes.panel.top);
    await page.screenshot({ path: testInfo.outputPath(`question-${name}.png`) });
  }
  await page.setViewportSize({ width: 390, height: 844 });

  // With the keyboard alone.
  await event.getByRole("radio", { name: "Wait" }).focus();
  await page.keyboard.press("ArrowUp");
  await expect(event.getByRole("radio", { name: "Sell grain" })).toBeChecked();
  await page.keyboard.press("Enter");
  const done = panel.getByText("You decided on “An empty treasury”: Sell grain.");
  await expect(done).toBeFocused({ timeout: PATIENCE });
  await expect(event).toHaveCount(0);
  await expect(button("History")).toBeVisible();
  await button("Past events").click();
  const past = panel.getByRole("region", { name: "An empty treasury (1500)" });
  await expect(past).toContainText("Your decision: Sell grain");
  await page.screenshot({ path: testInfo.outputPath("past.png") });
});
