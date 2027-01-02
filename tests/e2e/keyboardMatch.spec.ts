import { chooseName, expect, signIn, test } from "./fixtures";
import { button, press, reach, use } from "./keys";
import { calmLoadedMap } from "./tour";

// A real match with the keyboard alone. A started match counts towards the limit of its player for good, so this runs on
// the server of the tutorial, where alice does nothing else.

test.describe.configure({ timeout: 240_000 });
test.use({ actionTimeout: 30_000, viewport: { width: 1000, height: 700 } });

test("a player creates a match, starts it and leaves it", async ({ page, baseURL }, testInfo) => {
  await page.goto("/");
  await signIn(page, "alice");
  await chooseName(page, "Lapulapu");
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
  await calmLoadedMap(page);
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
