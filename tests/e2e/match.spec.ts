import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { mapReady, screenReady } from "./ready";
import { calmMap } from "./tour";

const canvas = (page: Page) => page.locator("canvas");
const home = (page: Page) => page.getByRole("heading", { name: "Imperyalismo" });

/** Waits until a match is open, in a single canvas. */
async function matchReady(page: Page) {
  await mapReady(page);
  await expect(canvas(page)).toHaveCount(1);
}

declare global {
  interface Window {
    /** The most canvases that were in the page at the same time. */
    mostCanvases: number;
  }
}

/** Opens the home page with /match as the next entry in the history. */
async function openHome(page: Page) {
  await page.addInitScript(() => {
    window.mostCanvases = 0;
    new MutationObserver(() => {
      const count = document.querySelectorAll("canvas").length;
      window.mostCanvases = Math.max(window.mostCanvases, count);
    }).observe(document, { childList: true, subtree: true });
  });
  await page.goto("/");
  await page.evaluate(() => {
    window.history.pushState(null, "", "/match");
    window.history.back();
  });
  await expect(page).toHaveURL("/");
  await screenReady(home(page), "the home page");
}

test("a match runs in one canvas that fills the page", async ({ page }) => {
  await page.goto("/match");
  await matchReady(page);
  await calmMap(page);
  expect(await canvas(page).boundingBox()).toEqual({ x: 0, y: 0, ...page.viewportSize() });
});

test("entering and leaving a match 20 times leaves nothing behind", async ({ page }) => {
  // Each round draws the whole map, which takes about a second without a graphics card, and four on a very busy
  // computer.
  test.setTimeout(240_000);
  const warnings: string[] = [];
  page.on("console", (message) => {
    // Chromium warns when canvases that nobody uses keep their graphics contexts.
    if (message.type() === "warning" && message.text().includes("context")) {
      warnings.push(message.text());
    }
  });
  await openHome(page);
  for (let i = 0; i < 20; i++) {
    await page.goForward();
    await matchReady(page);
    await page.goBack();
    await expect(home(page)).toBeVisible();
    await expect(canvas(page)).toHaveCount(0);
  }
  expect(await page.evaluate(() => window.mostCanvases)).toBe(1);
  expect(warnings).toEqual([]);
});

test("leaving a match while it is still starting leaves nothing behind", async ({ page }) => {
  await openHome(page);
  for (let i = 0; i < 20; i++) {
    // Each round waits a little longer, to interrupt the start at different points.
    await page.evaluate(async (delay) => {
      const changed = () =>
        new Promise((resolve) => window.addEventListener("popstate", resolve, { once: true }));
      let arrived = changed();
      window.history.forward();
      await arrived;
      await new Promise((resolve) => setTimeout(resolve, delay));
      arrived = changed();
      window.history.back();
      await arrived;
    }, i * 3);
  }
  await expect(home(page)).toBeVisible();
  await page.goForward();
  await matchReady(page);
  expect(await page.evaluate(() => window.mostCanvases)).toBe(1);
});

test("only a match downloads Phaser", async ({ page }) => {
  const scripts: string[] = [];
  page.on("request", (request) => {
    if (request.resourceType() === "script") {
      scripts.push(request.url());
    }
  });
  // The page itself reads the scripts again. Phaser's development build has 24 MB, which the browser
  // does not always keep for a test that asks for it later.
  const loadedPhaser = () =>
    page.evaluate(async (urls) => {
      const texts = await Promise.all(urls.map(async (url) => (await fetch(url)).text()));
      return texts.some((text) => text.includes("Phaser v"));
    }, scripts);

  await page.goto("/", { waitUntil: "networkidle" });
  expect(scripts.length).toBeGreaterThan(0);
  expect(await loadedPhaser()).toBe(false);

  await page.evaluate(() => {
    window.history.pushState(null, "", "/match");
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
  await matchReady(page);
  expect(await loadedPhaser()).toBe(true);
});
