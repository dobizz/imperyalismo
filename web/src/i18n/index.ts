/**
 * All text that the client itself shows. It comes from the files in `en/`, by a key such as "market.buy", in the language that
 * `startLanguage` has loaded before anything else. What the server sends, such as names and the texts of events, is content and
 * not here. See "Language and text" in docs/design/architecture.md.
 */
import { en, type Messages } from "./en";
import { chooseLanguage, LANGUAGES, SOURCE } from "./languages";
import { compose, type Part, parse, type Rules, type ValuesOf } from "./message";

type English = typeof en;
type Area = keyof English;
export type MessageKey = { [A in Area]: `${A}.${keyof English[A] & string}` }[Area];
type TextOf<Key> = Key extends `${infer A extends Area}.${infer Name}`
  ? Name extends keyof English[A]
    ? English[A][Name] & string
    : never
  : never;
/** The arguments after a key: nothing, or an object with a value for each name in the text. */
export type Args<Key extends MessageKey, Value = string | number> = Key extends MessageKey
  ? keyof ValuesOf<TextOf<Key>, Value> extends never
    ? []
    : [values: ValuesOf<TextOf<Key>, Value>]
  : never;
/** The keys of texts without values, for tables that say which text belongs to what. */
export type PlainKey = {
  [Key in MessageKey]: keyof ValuesOf<TextOf<Key>> extends never ? Key : never;
}[MessageKey];

/** A text of a list. Its key is the key of React as well: two texts can be the same in another language, and keys never are. */
export interface Line {
  readonly key: string;
  readonly text: string;
}

const STORED = "language";

let language = SOURCE;
let messages: Messages = en;
let formats = newFormats(SOURCE);
let parsed = new Map<string, readonly Part[]>();
/** Only for tests, see testTexts.ts. */
let hear: ((text: string, values: readonly unknown[]) => void) | undefined;

function newFormats(tag: string) {
  const number = new Intl.NumberFormat(tag, { maximumFractionDigits: 3 });
  const plurals = new Intl.PluralRules(tag);
  const rules: Rules = {
    plural: (count) => plurals.select(count),
    number: (value) => minus(number.format(value)),
  };
  return {
    number,
    rules,
    and: new Intl.ListFormat(tag),
    or: new Intl.ListFormat(tag, { type: "disjunction" }),
    order: new Intl.Collator(tag),
  };
}

/** A real minus sign, which is as wide as a plus. */
const minus = (text: string) => text.replace("-", "−");

const say = (text: string, values: readonly unknown[]): string => {
  hear?.(text, values);
  return text;
};

function partsOf(key: string): readonly Part[] {
  let parts = parsed.get(key);
  if (!parts) {
    const dot = key.indexOf(".");
    const area = key.slice(0, dot) as Area;
    const texts: Readonly<Record<string, string>> = messages[area];
    const source: Readonly<Record<string, string>> = en[area];
    const name = key.slice(dot + 1);
    parts = parse(texts[name] ?? source[name] ?? key);
    parsed.set(key, parts);
  }
  return parts;
}

/** The text of a key, with its values in their places. */
export function t<Key extends MessageKey>(key: Key, ...[values]: Args<Key>): string {
  const all = (values ?? {}) as Readonly<Record<string, string | number>>;
  return say(compose(partsOf(key), all, formats.rules).join(""), Object.values(all));
}

/** The pieces of a text whose values are not only text. `Rich` puts them on the screen. */
export function pieces<Value>(
  key: MessageKey,
  values: Readonly<Record<string, Value>>,
): (string | Value)[] {
  const found = compose(partsOf(key), values, formats.rules);
  for (const piece of found) {
    if (typeof piece === "string") {
      say(piece, Object.values(values));
    }
  }
  return found;
}

/** The language that the texts are in, such as "en". */
export const currentLanguage = (): string => language;

export const formatNumber = (value: number): string => formats.rules.number(value);

/** A decimal number that is given as text, so that nothing is rounded: "1234.5" is "1,234.5". */
export const formatDecimal = (value: string): string =>
  minus(formats.number.format(value as `${number}`));

/** With a sign for a gain too: "+5", "−5" or "0". */
export const formatSigned = (value: number): string =>
  `${value > 0 ? "+" : ""}${formatNumber(value)}`;

/** A price in a currency by its code, with exactly these places after the point. */
export const formatCurrency = (value: string, currency: string, places: number): string =>
  say(
    new Intl.NumberFormat(language, {
      style: "currency",
      currency,
      currencyDisplay: "code",
      minimumFractionDigits: places,
      maximumFractionDigits: places,
    }).format(value as `${number}`),
    [],
  );

/** "a, b, and c" */
export const formatList = (parts: readonly string[]): string =>
  say(formats.and.format(parts), parts);
/** "a, b, or c" */
export const formatChoice = (parts: readonly string[]): string =>
  say(formats.or.format(parts), parts);

/** Several facts in one line, which are no sentence. Empty ones are left out. */
export const formatFacts = (
  parts: readonly (string | false | undefined)[],
  between: " · " | ", " | ". " | " " = " · ",
): string => {
  const said = parts.filter((part) => typeof part === "string" && part !== "") as string[];
  return say(said.join(between), said);
};

/** Dates follow the region of the browser if it speaks the same language, so that a Briton does not read American dates. */
function dateLocale(): string {
  const base = language.split("-")[0];
  const near = navigator.languages.find((tag) => tag.split("-")[0] === base);
  return near ?? language;
}

/** A moment in the time zone of the player. */
export const formatMoment = (time: Date, dateStyle: "short" | "medium" = "medium"): string =>
  say(time.toLocaleString(dateLocale(), { dateStyle, timeStyle: "short" }), []);

/** A name as it stands in the middle of a sentence. English writes most goods and buildings small there. */
export const inText = (name: string): string => say(name.toLocaleLowerCase(language), [name]);

/** A text that begins a sentence. */
export const atStart = (text: string): string =>
  say(text.charAt(0).toLocaleUpperCase(language) + text.slice(1), [text]);

/** Sorts texts as the language does. */
export const compareTexts = (one: string, other: string): number =>
  formats.order.compare(one, other);

/** Uses another language from now on. What is on the screen stays as it is. */
export async function loadTexts(tag: string): Promise<void> {
  const chosen = LANGUAGES[tag] ?? (LANGUAGES[SOURCE] as (typeof LANGUAGES)[string]);
  messages = await chosen.load();
  language = LANGUAGES[tag] ? tag : SOURCE;
  formats = newFormats(language);
  parsed = new Map();
  document.documentElement.lang = language;
  document.documentElement.dir = chosen.dir;
}

/** Loads the language of the player. Everything that shows text must be imported after this, see main.tsx. */
export async function startLanguage(): Promise<void> {
  let stored: string | null = null;
  try {
    stored = localStorage.getItem(STORED);
  } catch {
    // The browser keeps nothing for this page.
  }
  const tag = chooseLanguage(stored, navigator.languages);
  try {
    await loadTexts(tag);
  } catch {
    await loadTexts(SOURCE);
  }
}

/** Keeps the choice of the player and loads the page again in that language. */
export function setLanguage(tag: string, reload = () => window.location.reload()): void {
  localStorage.setItem(STORED, tag);
  reload();
}

/** Calls the listener with every text and the values in it. For tests. */
export function listenToTexts(listener: typeof hear): void {
  hear = listener;
}
