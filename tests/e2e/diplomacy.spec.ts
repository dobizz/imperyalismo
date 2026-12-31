import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { another, call, player } from "./players";
import { calmLoadedMap } from "./tour";

// Portugal proposes a treaty, Japan answers with other terms, Portugal signs those and pays. Then they write to
// each other, and Portugal proposes a resolution to the Congress, whose vote is hours away. Each has a browser of its own. Not with alice, whom the other tests give all the matches she may have.

const SECOND = 1000;
/** Two browsers draw maps at once, which a busy machine does slowly. */
const PATIENCE = 30 * SECOND;
const PAID = 400;
const EVIL = `<script>window.hacked = 1</script><img src=x onerror="window.hacked = 1">`;

const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });
const panel = (page: Page) => page.getByRole("region", { name: "Diplomacy" });

test.use({ actionTimeout: PATIENCE });
const patiently = expect.configure({ timeout: PATIENCE });

/** Opens one page of the panel, which closes again first if need be. */
async function open(page: Page, name: string) {
  const tab = panel(page).getByRole("group", { name: "Show" }).getByRole("button", { name });
  if (!(await tab.isVisible())) {
    await button(page, "Diplomacy").click();
  }
  await tab.click();
}

/** What the builder says that the nation has. It leaves no draft. */
async function money(page: Page): Promise<number> {
  await open(page, "Write a treaty");
  await button(page, "Add to: You give").click();
  const line = panel(page).getByText(/^You have .* ducats\.$/);
  const amount = Number(/[\d,.]*\d/.exec(await line.innerText())?.[0].replaceAll(",", ""));
  await button(page, "Start again").click();
  return amount;
}

test("two players bargain over a treaty and write to each other", async ({
  page: carol,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(240 * SECOND);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const bob = other.page;
  await carol.setViewportSize({ width: 390, height: 844 });
  await bob.setViewportSize({ width: 1280, height: 720 });
  await carol.emulateMedia({ colorScheme: "dark" });
  const shot = async (page: Page, name: string) => {
    const sideways = (element: Element) => element.scrollWidth - element.clientWidth;
    expect(await panel(page).evaluate(sideways)).toBe(0);
    await page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  };
  await player(carol, "carol", "Sulayman");
  await player(bob, "bob", "Humabon");
  const { id } = await call(carol, baseURL, "post", "/api/matches", {
    name: "Bargaining",
    duration_days: 7,
    max_seats: 2,
  });
  await call(bob, baseURL, "post", `/api/matches/${id}/join`);
  await call(carol, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(bob, baseURL, "put", `/api/matches/${id}/nation`, { nation: "japan" });
  await call(carol, baseURL, "post", `/api/matches/${id}/start`);
  await Promise.all([carol.goto(`/match/${id}`), bob.goto(`/match/${id}`)]);
  await Promise.all([calmLoadedMap(carol), calmLoadedMap(bob)]);

  // Portugal offers a little money for a pact.
  await open(carol, "Nations");
  await shot(carol, "nations-small");
  const before = await money(bob);
  await open(carol, "Nations");
  await panel(carol).getByRole("button", { name: /Japan/ }).click();
  await button(carol, "Propose a treaty").click();
  await button(carol, "Add to: You give").click();
  await panel(carol).getByLabel("How many ducats").fill("100");
  await panel(carol).getByLabel("Kind of term: Both of you").selectOption("nonAggressionPact");
  await button(carol, "Add to: Both of you").click();
  await panel(carol).getByLabel("For how many hours").fill("48");
  await expect(panel(carol)).toContainText("Sending it sets aside 100 ducats at once.");
  await shot(carol, "builder-small");
  await button(carol, "Send proposal").click();
  await patiently(panel(carol).getByRole("region", { name: "From you" })).toContainText(
    "100 ducats",
  );

  // Japan wants more. The terms of the proposal are there already, seen from the other side.
  const news = bob.getByRole("region", { name: "Alerts" });
  await patiently(news).toContainText("(Portugal) has sent you a proposal.");
  await open(bob, "Proposals");
  await shot(bob, "proposals-large");
  await button(bob, /^Counter proposal 1 with/).click();
  await expect(panel(bob).getByRole("group", { name: "You get: Money or goods" })).toBeVisible();
  await panel(bob).getByLabel("How many ducats").fill(String(PAID));
  await shot(bob, "builder-large");
  await button(bob, "Send answer").click();

  // Portugal looks at it once more, and signs.
  const received = panel(carol).getByRole("region", { name: "To you" });
  await patiently(received).toContainText(`${PAID} ducats`);
  await expect(panel(carol)).toContainText("You have no open proposals.");
  await button(carol, /^Accept proposal/).click();
  await expect(received).toContainText(`Your signature takes ${PAID} ducats from you at once.`);
  await shot(carol, "sign-small");
  await button(carol, "Yes, sign").click();
  for (const [page, partner] of [
    [carol, /Japan/],
    [bob, /Portugal/],
  ] as const) {
    await open(page, "Nations");
    const back = button(page, "All nations");
    if (await back.isVisible()) {
      await back.click();
    }
    await panel(page).getByRole("button", { name: partner }).click();
    const treaties = panel(page).getByRole("region", { name: "Treaties in force" });
    await patiently(treaties.getByRole("listitem").first()).toContainText(`${PAID} ducats`);
    await expect(treaties).toContainText(/ends in 4[78] h/);
    await expect(panel(page)).toContainText("Non-aggression pact.");
  }
  await shot(bob, "nation-large");
  expect(await money(bob)).toBeGreaterThan(before + PAID / 2);

  // What looks like a page is only text.
  await open(carol, "Nations");
  await button(carol, "Messages").last().click();
  const writeTo = (page: Page) => panel(page).getByLabel(/^Write to/);
  await writeTo(carol).fill(EVIL);
  await button(carol, "Send").click();
  await patiently(panel(carol).getByRole("log")).toContainText(EVIL);
  await expect(writeTo(carol)).toHaveValue("");
  await patiently(news).toContainText("(Portugal) has written to you.");
  await open(bob, "Messages");
  await panel(bob).getByLabel("With").selectOption("portugal");
  const log = panel(bob).getByRole("log");
  await expect(log).toContainText(EVIL);
  await expect(log.locator("script, img")).toHaveCount(0);
  expect(await bob.evaluate(() => "hacked" in window)).toBe(false);
  await shot(carol, "chat-small");
  await shot(bob, "chat-large");

  // Whom Japan mutes is not told and is not heard, also after a reload.
  await button(bob, "Mute nation").click();
  await patiently(panel(bob)).toContainText("You have muted");
  await expect(log).not.toContainText("hacked");
  await writeTo(carol).fill("Are you there?");
  await writeTo(carol).press("Enter");
  await patiently(panel(carol).getByRole("log")).toContainText("Are you there?");
  await bob.reload();
  await calmLoadedMap(bob);
  await open(bob, "Messages");
  await panel(bob).getByLabel("With").selectOption("portugal");
  await patiently(panel(bob)).toContainText("You have muted");
  await expect(log).toContainText("There are no messages.");
  await shot(bob, "muted-large");

  // What a nation proposes to the Congress is public.
  await open(carol, "Congress");
  const proposed = (page: Page) => panel(page).getByRole("region", { name: "Resolutions" });
  await proposed(carol).getByLabel("A condemnation of a nation").check();
  await proposed(carol).getByLabel("Which nation").selectOption("japan");
  await button(carol, "Propose it").click();
  await patiently(button(carol, "Withdraw your resolution")).toBeVisible();
  await shot(carol, "congress-small");
  await open(bob, "Congress");
  await patiently(proposed(bob)).toContainText(/proposed by .*Portugal/);
  await shot(bob, "congress-large");
  await button(carol, "Withdraw your resolution").click();
  await patiently(proposed(bob)).toContainText("Nobody has proposed anything yet.");
  await other.close();
});
