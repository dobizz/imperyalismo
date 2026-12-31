import type { Locator, Page } from "@playwright/test";

// Playing with the keyboard alone.

export const press = (page: Page, key: string) => page.keyboard.press(key);
const focused = (locator: Locator) =>
  locator.evaluate((element) => element === document.activeElement);

/** Presses a key until a control has the focus, and fails if that never happens. */
export async function reach(page: Page, target: Locator, key = "Tab") {
  await target.waitFor();
  for (let i = 0; i < 150; i++) {
    if (await focused(target)) {
      return;
    }
    await press(page, key);
  }
  throw new Error(`the keyboard does not reach ${target}`);
}

export const button = (page: Page, name: string | RegExp) =>
  page.getByRole("button", { name, exact: true });

/** Goes to a button and presses it. */
export async function use(page: Page, target: Locator, key = "Tab") {
  await reach(page, target, key);
  await press(page, "Enter");
}
