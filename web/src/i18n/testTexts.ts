/**
 * Runs in every test, see `setupFiles` in vite.config.ts, and fails one that shows a text which does not come from the
 * translation files. It hears every text that `t` and the formats of `src/i18n` make. What is left of the screen without them
 * must be content, which a test makes up itself, so none of it may stand in the source of the client.
 */
import { afterEach, beforeEach, inject } from "vitest";
import { partsOf } from "../features/encyclopedia/names";
import { listenToTexts } from ".";

const ATTRIBUTES = [
  "aria-label",
  "aria-description",
  "aria-valuetext",
  "title",
  "alt",
  "placeholder",
];
/** Unicode tags mark names, see names.ts. */
const TAGS = /[\u{E0000}-\u{E007F}]|\u{E0001}/gu;
const HAS_WORD = /\p{L}{2}/u;
export const bare = (text: string) => text.replace(TAGS, "");

/** What tests make up as content although a word of it stands in the source too: keys of the content, and what players wrote. */
const CONTENT: ReadonlySet<string> = new Set([
  ...["archers", "grain", "paper", "sawmill", "timber", "UTC"],
  ...["A coast", "A quiet year", "Long war", "north sea", "Too early.", "Wuyi hills"],
  ...["hello all", "I know where you live", "All decisions of the moderators"],
  "<script>alert(1)</script> https://evil.example **bold**",
]);

/** Every text that this file of tests has made so far. */
export const heard: ReadonlySet<string> & { add: (text: string) => void } = new Set<string>();
const literals = new Set(inject("literals"));

/** What is left of a text without all that was heard, the longest first. */
export function rest(text: string, known: ReadonlySet<string>): string {
  if (known.has(text)) {
    return "";
  }
  let left = text;
  for (const one of [...known]
    .filter((one) => text.includes(one))
    .sort((a, b) => b.length - a.length)) {
    left = left.replaceAll(one, "|");
  }
  return left;
}

/** The words of the source in a rest, as whole words. */
export const strays = (left: string, words: ReadonlySet<string>): string[] =>
  [...words].filter((word) => {
    const at = left.indexOf(word);
    return (
      at >= 0 &&
      !/\p{L}/u.test(left[at - 1] ?? "") &&
      !/[\p{L}_]/u.test(left[at + word.length] ?? "")
    );
  });

/** The texts that a player can see or hear in an element. */
export function* textsIn(root: Element): Generator<string> {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
  for (let node: Node | null = walker.currentNode; node; node = walker.nextNode()) {
    if (node instanceof Element) {
      for (const name of ATTRIBUTES) {
        yield node.getAttribute(name) ?? "";
      }
    } else if (!node.parentElement?.closest("script, style, code")) {
      yield node.textContent ?? "";
    }
  }
}

listenToTexts((text) => {
  // A name in it becomes a link, and what is around the name stands alone.
  for (const part of [text, ...partsOf(text)]) {
    const said = bare(typeof part === "string" ? part : part.name).trim();
    if (HAS_WORD.test(said)) {
      heard.add(said);
    }
  }
});

// Some tests run without a document.
if (typeof document !== "undefined") {
  const found = new Set<string>();
  const seen = new Set<string>();
  const look = () => {
    for (const text of textsIn(document.body)) {
      const shown = bare(text).trim();
      if (HAS_WORD.test(shown) && !seen.has(shown) && !CONTENT.has(shown)) {
        seen.add(shown);
        const stray = strays(rest(shown, heard), literals);
        if (stray.length > 0) {
          found.add(`"${shown}" is not in the translation files: "${stray.join('", "')}"`);
        }
      }
    }
  };
  const observer = new MutationObserver(look);
  beforeEach(() => {
    found.clear();
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      characterData: true,
      attributeFilter: ATTRIBUTES,
    });
  });
  afterEach(() => {
    observer.disconnect();
    if (found.size > 0) {
      throw new Error([...found].join("\n"));
    }
  });
}
