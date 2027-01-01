// biome-ignore-all lint/suspicious/noTemplateCurlyInString: these are pieces of source.
// @vitest-environment node
import { expect, test } from "vitest";
import { allLiterals, isText, isTextInCode, literalsOf } from "./literals";

/**
 * Everything in the source that looks like a text and is none, by its file, with the reason. A text for players goes into
 * `src/i18n/en` and never here. What is no text, such as a name of a protocol, goes here and never into `src/i18n/en`. See
 * "Strings that are no texts" in docs/design/architecture.md.
 */
const ALLOWED: Readonly<Record<string, readonly string[]>> = {
  // A command for the operator, who reads English.
  "features/admin/EvidenceOf.tsx": ["go run ./cmd/replay {}"],
  // The keys of a list, whose texts are chosen by them.
  "features/diplomacy/CallsPage.tsx": ["join", "refuse"],
  // Selectors of CSS.
  "features/panel/keepFocus.ts": ["a[href], button, input, select, textarea, summary"],
  "features/units/UnitPanel.tsx": [
    "input, textarea, select, [contenteditable]",
    // What a browser calls these keys.
    "Escape",
    "Enter",
  ],
  // Fonts.
  "game/MapScene.ts": ["bold 20px system-ui, sans-serif"],
  "game/unitSheet.ts": ["bold 20px Georgia, 'Times New Roman', serif"],
};

test("no text for players stands in the source", () => {
  const wrong = allLiterals("src")
    .filter(isText)
    .filter(({ file, text }) => !ALLOWED[file]?.includes(text))
    .map(({ file, line, text, of }) => `src/${file}:${line} ${JSON.stringify(text)} ${of}`);
  expect(
    wrong,
    "A text for players goes into src/i18n/en. Anything else, such as a name of a protocol, stays in the source and goes " +
      "into ALLOWED with its reason.",
  ).toEqual([]);
});

test("no text for players is used as an address, a header, a key or an error, or compared", () => {
  const wrong = allLiterals("src")
    .filter(isTextInCode)
    .map(
      ({ file, line, text, textFor, textAs }) => `src/${file}:${line} ${text} ${textAs || textFor}`,
    );
  expect(
    wrong,
    "A translation would break this. Write the string in the source, and compare keys instead of texts.",
  ).toEqual([]);
});

test("the list of exceptions has nothing that is gone", () => {
  const found = new Set(allLiterals("src").map(({ file, text }) => `${file} ${text}`));
  const gone = Object.entries(ALLOWED)
    .flatMap(([file, texts]) => texts.map((text) => `${file} ${text}`))
    .filter((one) => !found.has(one));
  expect(gone).toEqual([]);
});

const textsOf = (source: string) =>
  literalsOf("a.tsx", source)
    .filter(isText)
    .map(({ text }) => text);

test.each([
  ["<p>Buy it</p>", "Buy it"],
  ["<p>{a} each</p>", "each"],
  ["<p>{a ? 'now' : b}</p>", "now"],
  ["<p>{a && `${b} left`}</p>", "{} left"],
  ["<img alt='map' />", "map"],
  ["<button aria-label={a ? `about ${b}` : c} />", "about {}"],
  ["const a = () => `at least ${b}`", "at least {}"],
  ["const a = { b: 'Not now' }", "Not now"],
  ["const a = b ?? 'Grain'", "Grain"],
  ["f('Two words')", "Two words"],
  ["const a = 'Two words' as const", "Two words"],
])("finds the text in %s", (source, text) => {
  expect(textsOf(source)).toEqual([text]);
});

test.each([
  "<p className='two words' id='a b'>{b}</p>",
  "<p>{t('market.buy')}</p>",
  "throw new Error('for the developer')",
  "class A extends BaseError { constructor() { super('for the developer') } }",
  "response.headers.get('Retry-After')",
  "new Headers({ a }).get(b) ?? fetch('/api/Two words')",
  "a.kind === 'Two words'",
  "type A = 'Two words'",
  "import a from './Two words'",
  "switch (a) { case 'Two words': b() }",
  "<p>{list.map((a) => <b key='Two words'>{a}</b>)}</p>",
  "const a = 'grain_farm'",
  "<p>·</p>",
])("finds no text in %s", (source) => {
  expect(textsOf(source)).toEqual([]);
});

const keysInCode = (source: string) =>
  literalsOf("a.tsx", source)
    .filter(isTextInCode)
    .map(({ text }) => text);

test.each([
  "response.headers.get(t('a.b'))",
  "fetch(t('a.b'))",
  "window.fetch(`/api/${t('a.b')}`)",
  "request('GET', c ? t('a.b') : d)",
  "new WebSocket(t('a.b'))",
  "window.localStorage.getItem(t('a.b'))",
  "window.addEventListener(t('a.b'), c)",
  "throw new Error(t('a.b'))",
  "class A extends Error { constructor() { super(t('a.b')) } }",
  "<p className={t('a.b')} />",
  "<p data-guide={t('a.b')} />",
  "<p data-guide={`page ${t('a.b')}`} />",
  "const a = b === t('a.b')",
  "if (t('a.b') !== b) { c() }",
  "<p>{a === t('a.b') && b}</p>",
  "const a = b === (c ? t('a.b') : d)",
  "const a = b === `${t('a.b')} c`",
  "const a = b === (t('a.b') as C)",
  "switch (a) { case t('a.b'): b() }",
  "switch (t('a.b')) { case a: b() }",
  "const a = b[t('a.b')]",
  "const a = { [t('a.b')]: b }",
  "const a = b.includes(t('a.b'))",
  "const a = b?.get(t('a.b'))",
  "const a = b === t('a.b', { c: d })",
])("finds the text that is used as code in %s", (source) => {
  expect(keysInCode(source)).toContain("a.b");
});

test.each([
  "<p title={t('a.b')}>{t('a.b')}</p>",
  "setProblem(t('a.b'))",
  "class A extends Scene { constructor() { super(t('a.b')) } }",
  "t('a.b', { name: t('a.c') })",
  "request('POST', path, { name: t('a.b') })",
  "const a = b === c ? t('a.b') : t('a.c')",
  "const a = b === c && t('a.b')",
  "const a = { title: t('a.b') }[c]",
  "const a = b.push(t('a.b'))",
  "const a = b.map((c) => c === d ? t('a.b') : c)",
  "switch (a) { case 'b': c(t('a.b')) }",
  "a === b(t('a.b'))",
])("finds no text that is used as code in %s", (source) => {
  expect(keysInCode(source)).toEqual([]);
});
