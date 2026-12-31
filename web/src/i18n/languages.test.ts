import { expect, test } from "vitest";
import { en } from "./en";
import { chooseLanguage, LANGUAGES, PSEUDO } from "./languages";
import { namesOf, parse } from "./message";

const some = ["en", "fil", "pt-BR", PSEUDO];

test.each([
  [null, ["en-GB"], "en"],
  [null, ["ja", "pt-PT", "en"], "pt-BR"],
  [null, ["FIL-ph"], "fil"],
  [null, ["ja"], "en"],
  [null, [], "en"],
  ["fil", ["en"], "fil"],
  ["gone", ["fil"], "fil"],
  [PSEUDO, ["en"], PSEUDO],
  [null, [PSEUDO], "en"],
])("stored %s, and a browser in %o: %s", (stored, wanted, chosen) => {
  expect(chooseLanguage(stored, wanted, some)).toBe(chosen);
});

test("every language has every text, with the values of the English one", async () => {
  for (const { load } of Object.values(LANGUAGES)) {
    const messages = (await load()) as unknown as Record<string, Record<string, string>>;
    for (const [area, english] of Object.entries(en)) {
      expect(Object.keys(messages[area] ?? {}).sort()).toEqual(Object.keys(english).sort());
      for (const [key, text] of Object.entries<string>(english)) {
        expect(namesOf(parse(messages[area]?.[key] ?? "{")), `${area}.${key}`).toEqual(
          namesOf(parse(text)),
        );
      }
    }
  }
});
