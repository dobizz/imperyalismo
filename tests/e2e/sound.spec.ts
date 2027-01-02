import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";
import { screenReady } from "./ready";

declare global {
  interface Window {
    /** The output of the music, once it has started. */
    music?: { gain: number; state: string };
  }
}

const mute = (page: Page) => page.getByRole("button", { name: "Mute" });
const music = (page: Page) => page.evaluate(() => window.music);

test("music starts at the first click, and mute lasts across a reload", async ({ page }) => {
  // The sound needs a match only for its address, so no player has to use up a seat.
  await page.route("**/api/matches/*", (route) =>
    route.fulfill({
      json: { id: "x", name: "Test match", status: "starting", seats: [] },
    }),
  );
  await page.route("**/api/nations", (route) => route.fulfill({ json: { nations: [] } }));
  await page.addInitScript(() => {
    // Each time Playwright looks at the page, the browser takes it for a gesture. Only the events of real ones are left.
    Object.defineProperty(navigator, "userActivation", { value: undefined });
    const connect = AudioNode.prototype.connect as (...to: unknown[]) => AudioNode;
    AudioNode.prototype.connect = function (this: AudioNode, ...to: unknown[]) {
      const [target] = to;
      if (this instanceof AudioBufferSourceNode && this.loop && target instanceof GainNode) {
        window.music = {
          get gain() {
            return target.gain.value;
          },
          get state() {
            return target.context.state;
          },
        };
      }
      return connect.apply(this, to);
    } as typeof connect;
  });
  await page.goto("/match/01890a5d-ac96-774b-bcce-b302099a8057");
  await screenReady(page.getByText("Test match"), "the match bar");
  // Nobody has signed in, so no map follows. The sound needs only the game.
  await screenReady(page.locator("canvas"), "the canvas of the game");
  expect(await music(page)).toBeUndefined();

  await page.getByText("Volume").click();
  await expect.poll(() => music(page)).toEqual({ gain: 0.5, state: "running" });
  await page.getByLabel("Music").press("ArrowRight");
  await expect.poll(async () => (await music(page))?.gain).toBeCloseTo(0.55);
  await mute(page).click();
  await expect.poll(async () => (await music(page))?.gain).toBe(0);

  await page.reload();
  await screenReady(mute(page), "the match bar");
  await expect(mute(page)).toHaveAttribute("aria-pressed", "true");
  await page.getByText("Volume").click();
  await expect.poll(() => music(page)).toEqual({ gain: 0, state: "running" });
  await expect(page.getByLabel("Music")).toHaveValue("55");
});
