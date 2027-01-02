import { expect, type Locator, type Page } from "@playwright/test";

// A start takes the longest of all that a test waits for: the browser compiles the scripts, the page asks the server who the
// player is, and the map makes its textures. On a very busy computer that is more than the 5 seconds for which Playwright
// waits by itself. So every test waits for a start with these two, and keeps the 5 seconds for what comes after it.

const SCREEN = 30_000;
const MAP = 60_000;

/** Waits for the first thing of a page that was just opened. `what` completes the sentence of the failure. */
export const screenReady = (first: Locator, what: string) =>
  expect(first, `${what} is there ${SCREEN / 1000} seconds after the page was opened`).toBeVisible({
    timeout: SCREEN,
  });

/**
 * Waits until the map has loaded and draws. The minimap shows which part of the world is on the screen only once the first
 * frame is drawn, and it does so in every language.
 */
export const mapReady = (page: Page) =>
  expect(
    page.getByTestId("minimap-view").first(),
    `the map has drawn its first frame within ${MAP / 1000} seconds`,
  ).toBeVisible({ timeout: MAP });
