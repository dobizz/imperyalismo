/**
 * Runs in every test, see `setupFiles` in vite.config.ts, and fails one that shows the name of a good, nation, technology or
 * event that does not open its page. It looks after each change of the document, also in the middle of a test.
 */
import { afterEach, beforeEach } from "vitest";
import { hasMark, type PageId, pagePath } from "./names";

/** Where a link inside would be invalid, or out of sight. */
const NO_PLACE = ["a a", "button a", "option a", "summary a", ".unseen a", "[aria-hidden=true] a"];
/** What the player sees as one thing. The page of a name in a button or list is to be opened from there. */
const NEAR = "li, form, section, .foreign, .where";

/** What is wrong with the names in the document. */
export function wrongNames(body: HTMLElement): string[] {
  const wrong: string[] = [];
  if (hasMark(body.textContent)) {
    wrong.push("a name was shown without its link: a component returned it bare");
  }
  for (const link of body.querySelectorAll(NO_PLACE.join(","))) {
    wrong.push(`the link "${link.textContent}" is inside something that cannot hold it`);
  }
  for (const control of body.querySelectorAll<HTMLElement>("[data-names]")) {
    const place = control.closest("select") ?? control;
    if (control instanceof HTMLOptionElement && !control.selected) {
      continue; // It can be opened once it is chosen.
    }
    for (const page of (control.dataset.names ?? "").split(" ")) {
      const path = pagePath(page as PageId);
      if (!(place.closest(NEAR) ?? body).querySelector(`a[href="${path}"]`)) {
        wrong.push(`"${control.textContent}" has no link to ${path} near it, see AboutNames`);
      }
    }
  }
  return wrong;
}

// Some tests run without a document.
if (typeof document !== "undefined") {
  const found = new Set<string>();
  const look = () => {
    for (const problem of wrongNames(document.body)) {
      found.add(problem);
    }
  };
  const observer = new MutationObserver(look);
  beforeEach(() => {
    found.clear();
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });
  });
  afterEach(() => {
    observer.disconnect();
    if (found.size > 0) {
      throw new Error([...found].join("\n"));
    }
  });
}
