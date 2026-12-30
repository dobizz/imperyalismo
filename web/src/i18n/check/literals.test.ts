// biome-ignore-all lint/suspicious/noTemplateCurlyInString: these are pieces of source.
// @vitest-environment node
import { expect, test } from "vitest";
import { allLiterals, isText, literalsOf } from "./literals";

/**
 * Everything in the source that looks like a text and is none, by its file. Nothing else may be here: a text for players goes
 * into `src/i18n/en`, see "Language and text" in docs/design/architecture.md.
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
  expect(wrong).toEqual([]);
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
