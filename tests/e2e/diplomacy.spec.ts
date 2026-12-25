import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { another, call, player } from "./players";

// Portugal proposes a treaty, Japan answers with other terms, Portugal signs those and pays. Then they write to
// each other. Each has a browser of its own.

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
  page: alice,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(240 * SECOND);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const bob = other.page;
  await alice.setViewportSize({ width: 390, height: 844 });
  await bob.setViewportSize({ width: 1280, height: 720 });
  await alice.emulateMedia({ colorScheme: "dark" });
  const shot = async (page: Page, name: string) => {
    const sideways = (element: Element) => element.scrollWidth - element.clientWidth;
    expect(await panel(page).evaluate(sideways)).toBe(0);
    await page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  };
  await player(alice, "alice", "Lapulapu");
  await player(bob, "bob", "Humabon");
  const { id } = await call(alice, baseURL, "post", "/api/matches", {
    name: "Bargaining",
    duration_days: 7,
    max_seats: 2,
  });
  await call(bob, baseURL, "post", `/api/matches/${id}/join`);
  await call(alice, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(bob, baseURL, "put", `/api/matches/${id}/nation`, { nation: "japan" });
  await call(alice, baseURL, "post", `/api/matches/${id}/start`);
  await Promise.all([alice.goto(`/match/${id}`), bob.goto(`/match/${id}`)]);

  // Portugal offers a little money for a pact.
  await open(alice, "Nations");
  await shot(alice, "nations-small");
  const before = await money(bob);
  await open(alice, "Nations");
  await panel(alice).getByRole("button", { name: /Japan/ }).click();
  await button(alice, "Propose a treaty").click();
  await button(alice, "Add to: You give").click();
  await panel(alice).getByLabel("How many ducats").fill("100");
  await panel(alice).getByLabel("Kind of term: Both of you").selectOption("nonAggressionPact");
  await button(alice, "Add to: Both of you").click();
  await panel(alice).getByLabel("For how many hours").fill("48");
  await expect(panel(alice)).toContainText("Sending it sets aside 100 ducats at once.");
  await shot(alice, "builder-small");
  await button(alice, "Send proposal").click();
  await patiently(panel(alice).getByRole("region", { name: "From you" })).toContainText(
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
  const received = panel(alice).getByRole("region", { name: "To you" });
  await patiently(received).toContainText(`${PAID} ducats`);
  await expect(panel(alice)).toContainText("You have no open proposals.");
  await button(alice, /^Accept proposal/).click();
  await expect(received).toContainText(`Your signature takes ${PAID} ducats from you at once.`);
  await shot(alice, "sign-small");
  await button(alice, "Yes, sign").click();
  for (const [page, partner] of [
    [alice, /Japan/],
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
  await open(alice, "Nations");
  await button(alice, "Messages").last().click();
  const writeTo = (page: Page) => panel(page).getByLabel(/^Write to/);
  await writeTo(alice).fill(EVIL);
  await button(alice, "Send").click();
  await patiently(panel(alice).getByRole("log")).toContainText(EVIL);
  await expect(writeTo(alice)).toHaveValue("");
  await patiently(news).toContainText("(Portugal) has written to you.");
  await open(bob, "Messages");
  await panel(bob).getByLabel("With").selectOption("portugal");
  const log = panel(bob).getByRole("log");
  await expect(log).toContainText(EVIL);
  await expect(log.locator("script, img")).toHaveCount(0);
  expect(await bob.evaluate(() => "hacked" in window)).toBe(false);
  await shot(alice, "chat-small");
  await shot(bob, "chat-large");

  // Whom Japan mutes is not told and is not heard, also after a reload.
  await button(bob, "Mute nation").click();
  await patiently(panel(bob)).toContainText("You have muted");
  await expect(log).not.toContainText("hacked");
  await writeTo(alice).fill("Are you there?");
  await writeTo(alice).press("Enter");
  await patiently(panel(alice).getByRole("log")).toContainText("Are you there?");
  await bob.reload();
  await open(bob, "Messages");
  await panel(bob).getByLabel("With").selectOption("portugal");
  await patiently(panel(bob)).toContainText("You have muted");
  await expect(log).toContainText("There are no messages.");
  await shot(bob, "muted-large");
  await other.close();
});
