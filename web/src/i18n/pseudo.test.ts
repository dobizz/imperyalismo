import { expect, test } from "vitest";
import { en } from "./en";
import { namesOf, parse } from "./message";
import { pseudo, pseudoText } from "./pseudo";

test("a text gets brackets, accents and a third more length, and keeps its values", () => {
  expect(pseudoText("Buy {goods}")).toBe("⟦Ɓüý {goods} ··⟧");
  expect(pseudoText("{n, plural, one {# unit} other {# units}}")).toBe(
    "⟦{n, plural, one {# üñíţ} other {# üñíţš}} ··⟧",
  );
});

test("every text has the same values, no plain letter, and is about a third longer", () => {
  const texts = pseudo(en) as unknown as Record<string, Record<string, string>>;
  for (const [area, english] of Object.entries(en)) {
    for (const [key, text] of Object.entries<string>(english)) {
      const other = texts[area]?.[key] ?? "";
      expect(namesOf(parse(other))).toEqual(namesOf(parse(text)));
      const [shown, before] = [other, text].map((one) =>
        // Without the syntax, which nobody sees.
        one.replace(/\{\w+, (plural|select),|(one|other|=\d+|\w+) (?=\{)|\{\w+\}|[{}]/g, ""),
      ) as [string, string];
      expect(shown.replace(/\b(one|other)\b/g, "")).not.toMatch(/[a-z]{2}/i);
      if (before.length > 20) {
        expect(shown.length).toBeGreaterThan(before.length * 1.15);
      }
    }
  }
});
