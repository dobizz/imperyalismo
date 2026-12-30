import type { Locator, Page } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";
import { calmMap, enter, enterMatch, MATCH, PAGES, PANELS } from "./tour";

// Everything here is done with the keyboard alone, as somebody does who cannot use a mouse. Only `page.keyboard` acts.

test.describe.configure({ timeout: 240_000 });
test.use({ actionTimeout: 30_000, viewport: { width: 1000, height: 700 } });
test.beforeEach(({ page: _ }, testInfo) => {
  test.skip(testInfo.project.name !== "production", "the same in both builds");
});

const press = (page: Page, key: string) => page.keyboard.press(key);
const focused = (locator: Locator) =>
  locator.evaluate((element) => element === document.activeElement);

/** Presses a key until a control has the focus, and fails if that never happens. */
async function reach(page: Page, target: Locator, key = "Tab") {
  await target.waitFor();
  for (let i = 0; i < 150; i++) {
    if (await focused(target)) {
      return;
    }
    await press(page, key);
  }
  throw new Error(`the keyboard does not reach ${target}`);
}

const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });

/** Goes to a button and presses it. */
async function use(page: Page, target: Locator, key = "Tab") {
  await reach(page, target, key);
  await press(page, "Enter");
}

/** Chooses an entry of a list by typing how it begins. */
async function choose(page: Page, list: Locator, letters: string) {
  await reach(page, list);
  await page.keyboard.type(letters);
  await expect(list.locator("option:checked")).toContainText(new RegExp(`^${letters}`, "i"));
}

/**
 * Goes through a page with Tab until it is back at its beginning. Says which stops show no mark for the focus or are not on
 * the screen, and whether the focus is stuck somewhere.
 */
async function walk(page: Page, name: string): Promise<string[]> {
  const wrong: string[] = [];
  await page.evaluate(() => {
    document.querySelectorAll("[data-walked]").forEach((one) => {
      one.removeAttribute("data-walked");
    });
    (document.activeElement as HTMLElement | null)?.blur();
  });
  let last = "";
  let times = 0;
  for (let i = 0; i < 250; i++) {
    await press(page, "Tab");
    const stop = await page.evaluate(async () => {
      const element = document.activeElement;
      if (!element || element === document.body) {
        return null;
      }
      const again = element.hasAttribute("data-walked");
      element.setAttribute("data-walked", "");
      const { outlineStyle, outlineWidth } = getComputedStyle(element);
      const onScreen = () => {
        const { top, bottom, left, right, width } = element.getBoundingClientRect();
        return bottom > 0 && top < innerHeight && right > 0 && left < innerWidth && width > 0;
      };
      let seen = onScreen();
      if (!seen) {
        // The browser may still be scrolling there.
        await new Promise((resolve) => setTimeout(resolve, 300));
        seen = onScreen();
      }
      const text = element.getAttribute("aria-label") ?? element.textContent ?? "";
      return {
        again,
        marked: outlineStyle !== "none" && Number.parseFloat(outlineWidth) >= 2,
        seen,
        what: `<${element.tagName.toLowerCase()} class="${element.className}"> ${text.trim().slice(0, 40)}`,
      };
    });
    if (!stop) {
      return wrong; // Past the last one is the browser itself.
    }
    if (stop.again) {
      if (stop.what !== last) {
        return wrong; // Around once.
      }
      // A field for a time has a stop for the hours, one for the minutes and so on.
      if (++times > 4) {
        return [...wrong, `${name}: stuck at ${stop.what}`];
      }
      continue;
    }
    last = stop.what;
    times = 0;
    if (!stop.marked || !stop.seen) {
      wrong.push(
        `${name}: ${stop.marked ? "not on the screen" : "no mark for the focus"}: ${last}`,
      );
    }
  }
  return [...wrong, `${name}: more than 250 stops`];
}

test("Tab goes through every page, and shows where it is", async ({ page }) => {
  await enter(page);
  const wrong: string[] = [];
  for (const { name, open } of PAGES) {
    await open(page);
    wrong.push(...(await walk(page, name)));
  }
  expect(wrong).toEqual([]);
});

test("the first link skips to the content", async ({ page }) => {
  await enter(page);
  await PAGES[0]?.open(page);
  // A page begins at its heading, so that is where the first Tab goes on from.
  await expect(page.locator("main h2").first()).toBeFocused();
  await reach(page, page.getByRole("link", { name: "Skip to the content" }), "Shift+Tab");
  await press(page, "Enter");
  await expect(page.locator("main")).toBeFocused();
  await press(page, "Tab");
  expect(await page.evaluate(() => document.activeElement?.closest("main, nav")?.tagName)).toBe(
    "MAIN",
  );
});

test("Tab goes around the bar, the map and the units", async ({ page }) => {
  await enterMatch(page);
  await calmMap(page);
  await press(page, "n");
  expect(await walk(page, "match")).toEqual([]);
});

for (const [i, panel] of PANELS.entries()) {
  test(`the panel for ${panel} opens, can be walked through, and gives the focus back`, async ({
    page,
  }) => {
    await enterMatch(page);
    await calmMap(page);
    const wrong: string[] = [];
    const opener = page.locator('.match-bar > [data-guide^="panel "]').nth(i);
    await use(page, opener);
    await expect(page.locator(".panel h2")).toBeFocused();
    const tabs = page.locator('.panel [data-guide^="page "]');
    for (let tab = 0; tab < Math.max(1, await tabs.count()); tab++) {
      if (tab > 0) {
        await use(page, tabs.nth(tab));
      }
      wrong.push(...(await walk(page, `${panel} ${tab + 1}`)));
    }
    await press(page, "Escape");
    await expect(page.locator(".panel")).toHaveCount(0);
    await expect(opener).toBeFocused();
    expect(wrong).toEqual([]);
  });
}

test("a player creates a match, starts it and leaves it", async ({ page, baseURL }, testInfo) => {
  await page.goto("/");
  await signIn(page, "bob");
  await chooseName(page, "Humabon");
  const name = `By keyboard ${testInfo.repeatEachIndex}`;
  await page.goto("/");
  await use(page, page.getByRole("link", { name: "Create a match" }));
  await expect(page).toHaveURL(/\/lobby\/new$/);
  await expect(page.locator("main h2").first()).toBeFocused();
  await reach(page, page.getByLabel("Name of the match"));
  await press(page, "ControlOrMeta+a");
  await page.keyboard.type(name);
  const bots = page.locator("main fieldset select").last();
  await reach(page, bots);
  await page.keyboard.type("1");
  await expect(bots).toHaveValue("1");
  await use(page, button(page, "Create match"));
  await expect(page.getByRole("heading", { name })).toBeFocused();
  await use(page, button(page, /^Start/));
  await expect(page).toHaveURL(/\/match\//, { timeout: 30_000 });
  await use(page, button(page, "Leave match…"));
  // The dialog keeps the focus, and Escape gives it back.
  await expect(button(page, "Keep playing")).toBeFocused();
  for (let i = 0; i < 6; i++) {
    await press(page, "Tab");
    expect(await page.evaluate(() => document.activeElement?.closest("[role=alertdialog]")))
      .not //
      .toBeNull();
  }
  await press(page, "Escape");
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await expect(button(page, "Leave match…")).toBeFocused();
  await press(page, "Enter");
  await use(page, page.getByRole("alertdialog").locator(".button.danger"));
  await expect(page).toHaveURL(`${baseURL}/`, { timeout: 30_000 });
});

test("the map moves, zooms, and takes a unit and an order", async ({ page }) => {
  const server = await enterMatch(page);
  const box = page.getByTestId("minimap-view").first();
  const place = async () => {
    const style = await box.getAttribute("style");
    const of = (name: string) => Number(new RegExp(`${name}: ([\\d.]+)%`).exec(style ?? "")?.[1]);
    return { left: of("left"), top: of("top"), width: of("width") };
  };
  const map = page.getByRole("application", { name: "Map", exact: true });
  await reach(page, map);
  await expect(page.locator(".crosshair")).toBeVisible();
  const start = await place();
  await press(page, "Shift+ArrowRight");
  await expect.poll(place).not.toEqual(start);
  const { left } = await place();
  expect(left - start.left).toBeCloseTo(100 / 360, 1);
  await press(page, "Shift+ArrowLeft");
  await expect.poll(async () => (await place()).left).toBeCloseTo(start.left, 2);
  await press(page, "-");
  await expect.poll(async () => (await place()).width).toBeGreaterThan(start.width);
  await press(page, "+");

  // The next army comes to the middle of the screen, where Space finds it on the map.
  await press(page, "n");
  const orders = page.getByRole("toolbar", { name: "Orders" });
  await expect(orders).toBeVisible();
  await press(page, "Escape");
  await expect(orders).toHaveCount(0);
  await press(page, " ");
  await expect(orders).toBeVisible();
  await press(page, "m");
  await press(page, "Shift+ArrowLeft");
  await press(page, " ");
  await expect.poll(() => server.commands.at(-1)?.case).toBe("moveUnits");

  // The small map moves the camera by a tenth of the world.
  await reach(page, page.getByRole("application", { name: "Minimap" }));
  const before = await place();
  await press(page, "ArrowDown");
  await expect.poll(async () => (await place()).top - before.top).toBeCloseTo(10, 0);
  // And Tab leaves both.
  await press(page, "Tab");
  expect(await page.evaluate(() => document.activeElement?.closest(".minimap, .map"))).toBeNull();
});

test("an order takes its place from a list", async ({ page }) => {
  const server = await enterMatch(page);
  await calmMap(page);
  await use(page, button(page, "Next army"));
  await use(page, button(page, "Move"));
  await choose(page, page.getByLabel("Or from a list"), "The middle");
  await use(page, button(page, "Go"));
  await expect.poll(() => server.commands.at(-1)?.case).toBe("moveUnits");
});

test("a player trades, signs a treaty and answers an event", async ({ page }) => {
  const server = await enterMatch(page);
  await calmMap(page);
  const bar = (panel: string) => page.locator(`.match-bar > [data-guide="panel ${panel}"]`);
  const tab = (name: string | RegExp) => page.locator(".panel").getByRole("button", { name });
  await use(page, bar("Market"));
  await use(page, tab("New offer"));
  await reach(page, page.getByLabel("Sell", { exact: true }));
  await press(page, "ArrowDown"); // To "Buy".
  await expect(page.getByLabel("Buy", { exact: true })).toBeChecked();
  await choose(page, page.getByLabel("Good", { exact: true }), "timber");
  await reach(page, page.getByLabel("Quantity"));
  await page.keyboard.type("3");
  await reach(page, page.getByLabel(/^Price/));
  await page.keyboard.type("1.5");
  await use(page, button(page, "Post offer"));
  await expect.poll(() => server.commands.at(-1)?.case).toBe("postOffer");
  await press(page, "Escape");

  await use(page, bar("Diplomacy"));
  await use(page, tab(/^Proposals/));
  await use(
    page,
    page
      .locator(".panel")
      .getByRole("button", { name: /^Accept proposal/ })
      .first(),
  );
  await use(page, page.locator(".panel .button:not(.quiet)").first());
  await expect.poll(() => server.commands.at(-1)?.case).toBe("acceptTreaty");
  await press(page, "Escape");

  await use(page, bar("History"));
  const choice = page.locator('.panel form input[type="radio"]').first();
  await reach(page, choice);
  await press(page, " ");
  await use(page, button(page, "Decide"));
  await expect.poll(() => server.commands.at(-1)?.case).toBe("chooseEvent");
});

test("typing in a field gives no orders", async ({ page }) => {
  const server = await enterMatch(page);
  await calmMap(page);
  await press(page, "n");
  await use(page, page.locator('[data-guide="panel Diplomacy"]'));
  await use(page, page.locator(".panel").getByRole("button", { name: "Messages" }));
  const words = page.locator(".panel textarea");
  await reach(page, words);
  await page.keyboard.type("hjkxmn");
  await expect(words).toHaveValue("hjkxmn");
  expect(server.commands).toEqual([]);
  expect(page.url()).toContain(MATCH);
});
