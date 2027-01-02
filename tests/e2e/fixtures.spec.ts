import { test as plain } from "@playwright/test";
import { collectErrors, expect } from "./fixtures";
import { ID, playServer, snapshot } from "./playServer";
import { mapReady } from "./ready";

plain("page errors are noticed", async ({ page }) => {
  const errors = collectErrors(page);
  await page.goto("/");
  await page.evaluate(() => {
    console.warn("only a warning");
    console.error("logged");
    setTimeout(() => {
      throw new Error("thrown");
    });
  });
  await expect.poll(() => errors.length).toBe(2);
  expect(errors[0]).toContain("console: logged");
  expect(errors[1]).toContain("thrown");
});

plain("the made-up server keeps the connection of a match that takes long", async ({ page }) => {
  await page.clock.install();
  const server = await playServer(page, () => snapshot());
  await page.goto(`/match/${ID}`);
  await mapReady(page);
  const status = page.locator(".match-bar").getByRole("status").first();
  await expect(status).toHaveText("Live");
  // The client asks for a sign of life after 5 seconds of silence, and connects again after 15.
  for (let i = 1; i <= 4; i++) {
    await page.clock.fastForward(6_000);
    await expect.poll(server.pings).toBeGreaterThanOrEqual(i);
  }
  await expect(status).toHaveText("Live");
  expect(server.sockets()).toEqual({ all: 1, open: 1 });
});
