/**
 * Names that know their page. The catalogue and the list of nations give each name of a good, nation, technology or event
 * with a mark, and so do the records with that of a topic, so that it can go through any sentence and still open its page: the JSX runtime in `jsx/` turns every marked
 * name on the screen into a link.
 *
 * The mark is made of Unicode tag characters, which nobody sees and which sorting ignores. So a name that leaves React,
 * where nothing removes the mark, still looks right.
 */

export const KINDS = ["good", "nation", "technology", "event", "topic"] as const;
export type Kind = (typeof KINDS)[number];

/** A page of the encyclopedia, as "good/tea". */
export type PageId = `${Kind}/${string}`;

const START = "\u{E0001}";
const END = "\u{E007F}";
const TAGS = 0xe0000;
const MARKED = new RegExp(`${START}([^${START}-${END}]*)([\u{E0020}-\u{E007E}]+)${END}`, "gu");

/** Gives a name the mark of its page. */
export function mark(kind: Kind, key: string, name: string): string {
  const id = Array.from(`${kind}/${key}`, (letter) =>
    String.fromCodePoint(TAGS + letter.charCodeAt(0)),
  );
  return `${START}${name}${id.join("")}${END}`;
}

export const hasMark = (text: string): boolean => text.includes(START);

/** The same text without marks, for what cannot hold a link. */
export const plain = (text: string): string => (hasMark(text) ? text.replace(MARKED, "$1") : text);

export interface NamePart {
  readonly page: PageId;
  readonly name: string;
}

/** Splits a text into names with a page and what is between them. */
export function partsOf(text: string): (string | NamePart)[] {
  const parts: (string | NamePart)[] = [];
  let end = 0;
  for (const match of text.matchAll(MARKED)) {
    const [whole, name = "", tags = ""] = match;
    if (match.index > end) {
      parts.push(text.slice(end, match.index));
    }
    const page = Array.from(tags, (tag) =>
      String.fromCharCode((tag.codePointAt(0) as number) - TAGS),
    ).join("");
    parts.push({ page: page as PageId, name });
    end = match.index + whole.length;
  }
  if (end < text.length) {
    parts.push(text.slice(end));
  }
  return parts;
}

/** The names in a text, each page once. */
export function namesIn(text: string): NamePart[] {
  const names = partsOf(text).filter((part) => typeof part !== "string");
  return [...new Map(names.map((name) => [name.page, name])).values()];
}

export const INDEX = "/encyclopedia";
export const pagePath = (page: PageId): string => `${INDEX}/${page}`;

const PATH = new RegExp(`^${INDEX}(?:/(${KINDS.join("|")})/([a-z0-9_]+))?$`);

/** What an address of the encyclopedia shows, or undefined for any other address. Without a kind it is the index. */
export function readPath(path: string): { kind?: Kind; key: string } | undefined {
  const match = PATH.exec(path);
  return match ? { ...(match[1] && { kind: match[1] as Kind }), key: match[2] ?? "" } : undefined;
}
