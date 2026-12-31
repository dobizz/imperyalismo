import { expect, nationsByLength, test, tick } from "./fixtures";
import { look } from "./look";
import { call, player } from "./players";
import { calmLoadedMap } from "./tour";

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

test.use({ actionTimeout: PATIENCE });

// The event is invented, see quickContent.ts.
test("in a match a name of each kind opens its page, and the match goes on", async ({
  page,
  baseURL,
}, testInfo) => {
  test.setTimeout(5 * 60 * SECOND);
  const origin = baseURL ?? "";
  // A small screen, because without a graphics card a large map slows down every step.
  await page.setViewportSize({ width: 390, height: 844 });
  await player(page, "carol", "Sulayman");
  const { id } = await call(page, origin, "post", "/api/matches", {
    name: "Reading",
    duration_days: 7,
    max_seats: 3,
    private: true,
    bots: ["easy", "easy"],
  });
  const [{ key: nation, name: nationName }] = await nationsByLength(page);
  await call(page, origin, "put", `/api/matches/${id}/nation`, { nation });
  await call(page, origin, "post", `/api/matches/${id}/start`);
  const sockets: string[] = [];
  page.on("websocket", (socket) => {
    if (socket.url().includes("/ws/")) {
      sockets.push(socket.url());
    }
  });
  await page.goto(`/match/${id}`);
  const button = (name: string | RegExp) => page.getByRole("button", { name, exact: true });
  const dialog = page.getByRole("dialog", { name: "Encyclopedia" });
  await expect(button("Economy")).toBeVisible({ timeout: PATIENCE });
  await expect(page.getByText("Loading the map…")).toHaveCount(0);
  await calmLoadedMap(page);
  // A new map would be another element.
  await page
    .locator("canvas")
    .first()
    .evaluate((canvas) => canvas.setAttribute("data-first", ""));
  const connected = sockets.length;

  /** Follows a link, checks the page over the match, and comes back to where the player was. */
  const visit = async (kind: string, name: string, link = page.getByRole("link", { name })) => {
    await link.first().click();
    const heading = dialog.getByRole("heading", { level: 2 });
    await expect(heading).toHaveText(name, { ignoreCase: true });
    await expect(heading).toBeFocused();
    await expect(dialog.getByText(kind, { exact: true })).toBeVisible();
    await expect(dialog.getByRole("heading", { name: /sources$/i })).toBeVisible();
    // The match goes on below.
    const before = await tick(page);
    await expect.poll(() => tick(page), { timeout: PATIENCE }).toBeGreaterThan(before);
    await look(page, kind.replaceAll(" ", "-"), (file) => testInfo.outputPath(file));
    await page.setViewportSize({ width: 390, height: 844 });
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
    await expect(link.first()).toBeFocused();
    expect(new URL(page.url()).pathname).toBe(`/match/${id}`);
  };

  await visit(
    "Nation",
    nationName,
    page.locator(".match-bar").getByRole("link", { name: nationName }),
  );

  await button("Economy").click();
  const economy = page.getByRole("region", { name: "Economy" });
  await visit("Good", "Timber", economy.getByRole("link", { name: "Timber" }));
  await expect(economy).toBeVisible();
  await page.keyboard.press("Escape");

  await button("Knowledge").click();
  const knowledge = page.getByRole("region", { name: "Knowledge" });
  const tech = knowledge.getByRole("heading", { level: 4 }).first();
  await visit("Technology", await tech.innerText(), tech.getByRole("link"));
  await button("Spies").click();
  for (let hired = 1; hired <= 4; hired++) {
    await button("Hire a spy for 200 ducats").click();
    await expect(
      page.getByRole("region", { name: "Your spies" }).getByRole("listitem"),
    ).toHaveCount(hired, { timeout: PATIENCE });
  }
  await page.keyboard.press("Escape");

  await button("History (1), waiting for you").click({ timeout: 90 * SECOND });
  const event = page.getByRole("region", { name: "An empty treasury" });
  // What the player chose, but has not sent, is still there afterwards.
  await event.getByRole("radio", { name: "Sell grain" }).check();
  await visit(
    "Historical event",
    "An empty treasury",
    event.getByRole("heading").getByRole("link"),
  );
  await expect(event.getByRole("radio", { name: "Sell grain" })).toBeChecked();

  // From the match bar to the search and a page, with the keyboard alone.
  await page.locator(".match-bar").getByRole("link", { name: "Encyclopedia" }).focus();
  await page.keyboard.press("Enter");
  await expect(dialog.getByRole("heading", { name: "Encyclopedia" })).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(dialog.getByRole("searchbox", { name: "Search" })).toBeFocused();
  await page.keyboard.type("dai viet");
  await expect(dialog.getByRole("status")).toHaveText(/found/);
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await expect(dialog.getByRole("heading", { level: 2 })).toHaveText(/^Đại Việt/);
  await dialog.getByRole("button", { name: "Back" }).click();
  await expect(dialog.getByRole("searchbox")).toHaveValue("dai viet");
  await dialog.getByRole("button", { name: "Close" }).click();

  // It was the same connection and the same map all the time.
  expect(sockets).toHaveLength(connected);
  await expect(page.locator("canvas[data-first]")).toHaveCount(1);
});
