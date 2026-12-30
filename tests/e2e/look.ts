import { expect, type Page } from "@playwright/test";

const LOOKS = [
  ["phone-dark", "dark", 320],
  ["desktop-light", "light", 1280],
] as const;

/** Takes pictures of a page of the encyclopedia, which never scrolls sideways. */
export async function look(page: Page, name: string, path: (name: string) => string) {
  for (const [look, colorScheme, width] of LOOKS) {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize({ width, height: 800 });
    const wide = await page
      .getByRole("article")
      .evaluate((article) => article.scrollWidth - article.clientWidth);
    expect(wide).toBe(0);
    await page.screenshot({ path: path(`${name}-${look}.png`) });
  }
}
