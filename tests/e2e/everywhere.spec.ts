import AxeBuilder from "@axe-core/playwright";
import type { Page, TestInfo } from "@playwright/test";
import { expect, test } from "./fixtures";
import { screenReady } from "./ready";
import { tourMap, tourPages, tourPanels, tourTutorial, WRITTEN } from "./tour";

// Goes through every screen, panel and dialog and looks at things that must be so on all of them.

test.describe.configure({ timeout: 240_000 });
test.use({ actionTimeout: 15_000 });

type Look = (page: Page, name: string) => Promise<string[]>;

const TOURS = {
  pages: tourPages,
  panels: tourPanels,
  "the map": tourMap,
  "the tutorial": tourTutorial,
};
const PARTS = Object.keys(TOURS) as (keyof typeof TOURS)[];

/** Calls `look` on every screen of a part, and goes on to the others if it finds something. */
async function everywhere(
  page: Page,
  look: Look,
  part: keyof typeof TOURS,
  testInfo: TestInfo,
  language?: string,
) {
  await TOURS[part](
    page,
    async (name) => {
      if (process.env.E2E_PICTURES) {
        await page.screenshot({ path: testInfo.outputPath(`${name.replaceAll(" ", "-")}.png`) });
      }
      expect.soft(await look(page, name), name).toEqual([]);
    },
    language,
  );
}

/** What axe finds against WCAG 2.1 AA, which is about half of what can be wrong. */
const axe: Look = async (page) => {
  const { violations } = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "best-practice"])
    .analyze();
  return violations.flatMap(({ id, nodes }) =>
    nodes.slice(0, 3).map(({ target, failureSummary }) => `${id} at ${target}: ${failureSummary}`),
  );
};

/** What a player cannot get at: a page that scrolls sideways, text that is cut off, and controls beside the screen. */
const cutOff: Look = (page) =>
  page.evaluate(() => {
    const wrong: string[] = [];
    const root = document.documentElement;
    if (root.scrollWidth > innerWidth) {
      wrong.push(`the page is ${root.scrollWidth} wide on a screen of ${innerWidth}`);
    }
    const nameOf = (element: Element) =>
      `<${element.tagName.toLowerCase()} class="${element.className}"> ${element.textContent?.trim().slice(0, 40)}`;
    for (const element of document.body.querySelectorAll<HTMLElement>("*")) {
      if (element.closest(".unseen, .skip, svg, canvas, option") || !element.checkVisibility()) {
        continue;
      }
      const { overflowX, overflowY } = getComputedStyle(element);
      const sideways = element.scrollWidth > element.clientWidth + 1;
      // A table may be wider than the screen, if it scrolls on its own and the keyboard reaches it.
      if (
        overflowX !== "visible" &&
        sideways &&
        !element.matches(".wide, input, select, textarea")
      ) {
        wrong.push(`cut off or scrolls sideways: ${nameOf(element)}`);
      }
      if (/hidden|clip/.test(overflowY) && element.scrollHeight > element.clientHeight + 1) {
        wrong.push(`cut off below: ${nameOf(element)}`);
      }
      if (element.matches("a, button, input, select, textarea, summary")) {
        const { left, right } = element.getBoundingClientRect();
        if ((left < -1 || right > innerWidth + 1) && !element.closest(".wide")) {
          wrong.push(`beside the screen: ${nameOf(element)}`);
        }
      }
    }
    return wrong.slice(0, 8);
  });

for (const part of PARTS) {
  for (const colorScheme of ["light", "dark"] as const) {
    test(`axe finds nothing on any screen: ${part}, ${colorScheme}`, async ({ page }, testInfo) => {
      test.skip(testInfo.project.name !== "production", "the same in both builds");
      await page.setViewportSize({ width: 1000, height: 600 });
      await page.emulateMedia({ colorScheme });
      await everywhere(page, axe, part, testInfo);
    });
  }

  test(`everything fits on 320 pixels: ${part}`, async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== "production", "the same in both builds");
    // As wide as a page of 1280 pixels at 400%.
    await page.setViewportSize({ width: 320, height: 568 });
    await everywhere(page, cutOff, part, testInfo);
  });

  test(`everything fits with text of twice the size: ${part}`, async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== "production", "the same in both builds");
    await page.setViewportSize({ width: 1280, height: 720 });
    // As a player sets it in the browser.
    await page.addInitScript(() => {
      new MutationObserver((_, observer) => {
        if (document.head) {
          document.head.append(
            Object.assign(document.createElement("style"), { textContent: "html{font-size:200%}" }),
          );
          observer.disconnect();
        }
      }).observe(document, { childList: true, subtree: true });
    });
    await everywhere(page, cutOff, part, testInfo);
  });
}

// The pseudo-language is in the development build alone.
const ADDRESS = /https?:\/\/\S+/g;
const NO_TEXT: readonly RegExp[] = [
  // Dates are written by the browser, which has no such language.
  /\b(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d+, \d{4}(, \d+:\d\d\s[AP]M)?/g,
  // The word before the last of a list, which the browser writes as well. It never stands between words.
  /(?<![a-z],? ?)\b(and|or)\b(?! ?[a-z])/g,
  // The word that deletes an account.
  /\bDELETE\b/g,
  // The name of the game, and the companies that a player signs in with.
  /\b(Imperyalismo|Google|Microsoft|Apple)\b/g,
  // What stands on a key.
  /\b(Ctrl|Esc|Shift)\b/g,
];

/** The visible texts that are neither in the pseudo-language nor content, which `known` has. */
const untranslated = async (page: Page, known: RegExp) => {
  const texts = await page.evaluate(() => {
    const found: string[] = [document.title];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_ALL);
    for (let node: Node | null = walker.currentNode; node; node = walker.nextNode()) {
      if (node instanceof Element) {
        for (const name of ["aria-label", "aria-description", "title", "alt", "placeholder"]) {
          found.push(node.getAttribute(name) ?? "");
        }
      } else if (
        node instanceof Text &&
        !node.parentElement?.closest("script, style, code, [translate=no]")
      ) {
        found.push(node.data);
      }
    }
    return [...new Set(found)];
  });
  return texts.flatMap((text) => {
    const left = [ADDRESS, known, ...NO_TEXT].reduce((rest, one) => rest.replace(one, "|"), text);
    // All letters of the pseudo-language have an accent.
    return /[a-z]{2}/i.test(left)
      ? [`${JSON.stringify(text.slice(0, 150))} has ${left.slice(0, 80)}`]
      : [];
  });
};

/** Every text of the game data: the names, and what the encyclopedia and the events say. */
async function contentOf(page: Page): Promise<RegExp> {
  const texts = new Set<string>(Object.values(WRITTEN));
  const collect = (value: unknown) => {
    if (typeof value === "string") {
      // The address in a source is a link of its own, and splits the text.
      // So do the paragraphs of a text.
      for (const part of value.split("\n").flatMap((line) => line.split(ADDRESS))) {
        texts.add(part);
        // Until the names have come, the client shows the key.
        texts.add(part.replaceAll("_", " "));
      }
    } else if (typeof value === "object" && value !== null) {
      Object.values(value).forEach(collect);
    }
  };
  for (const path of ["/api/catalogue", "/api/nations", "/api/encyclopedia"]) {
    collect(await (await page.request.get(path)).json());
  }
  const escaped = [...texts]
    .filter((text) => /[a-z]{2}/i.test(text))
    .sort((a, b) => b.length - a.length)
    .map((text) => RegExp.escape(text));
  return new RegExp(`(?<![a-z])(${escaped.join("|")})(?![a-z])`, "gi");
}

for (const part of PARTS) {
  for (const width of [320, 1280]) {
    test(`no text is left untranslated, and longer texts fit: ${part}, ${width}`, async ({
      page,
    }, testInfo) => {
      test.skip(testInfo.project.name !== "development", "players do not get this language");
      await page.setViewportSize({ width, height: 720 });
      let known: RegExp | undefined;
      await everywhere(
        page,
        async (page, name) => {
          known ??= await contentOf(page);
          return [...(await untranslated(page, known)), ...(await cutOff(page, name))];
        },
        part,
        testInfo,
        "en-XA",
      );
    });
  }
}

test("players do not get the pseudo-language", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "production", "the development build has it");
  await page.addInitScript(() => localStorage.setItem("language", "en-XA"));
  await page.goto("/");
  await screenReady(
    page.getByRole("link", { name: "Other ways to sign in" }),
    "the way to sign in",
  );
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page.locator("html")).toHaveAttribute("dir", "ltr");
});
