import { test as plain } from "@playwright/test";
import { collectErrors, expect } from "./fixtures";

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
