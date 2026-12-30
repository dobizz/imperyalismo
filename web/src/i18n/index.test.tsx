import { readFileSync } from "node:fs";
import { render } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { mark } from "../features/encyclopedia/names";
import {
  atStart,
  compareTexts,
  currentLanguage,
  formatChoice,
  formatCurrency,
  formatDecimal,
  formatFacts,
  formatList,
  formatMoment,
  formatNumber,
  formatSigned,
  inText,
  loadTexts,
  setLanguage,
  startLanguage,
  t,
} from ".";
import { sourceFiles } from "./check/literals";
import { en } from "./en";
import { LANGUAGES, PSEUDO } from "./languages";
import { Rich } from "./Rich";

afterEach(async () => {
  localStorage.clear();
  vi.restoreAllMocks();
  await loadTexts("en");
});

test("numbers, lists and signs are written as in the language", () => {
  expect(formatNumber(-1234.5)).toBe("−1,234.5");
  expect(formatDecimal("12345678901234567890.25")).toBe("12,345,678,901,234,567,890.25");
  expect([5, -5, 0].map(formatSigned)).toEqual(["+5", "−5", "0"]);
  expect(formatCurrency("5.99", "USD", 2)).toBe("USD\u00a05.99");
  expect(formatList(["a", "b", "c"])).toBe("a, b, and c");
  expect(formatChoice(["a", "b"])).toBe("a or b");
  expect(formatFacts(["a", false, "", undefined, "b"])).toBe("a · b");
  expect(inText("Iron ore")).toBe("iron ore");
  expect(atStart("iron ore")).toBe("Iron ore");
  expect(["b", "ä", "a"].sort(compareTexts)).toEqual(["a", "ä", "b"]);
});

test("dates follow the region of the browser if it speaks the language", () => {
  const time = new Date(2026, 6, 4, 15, 30);
  const languages = vi.spyOn(navigator, "languages", "get");
  languages.mockReturnValue(["en-GB"]);
  expect(formatMoment(time)).toMatch(/^4 Jul 2026,/);
  languages.mockReturnValue(["en-US"]);
  expect(formatMoment(time)).toMatch(/^Jul 4, 2026,/);
  languages.mockReturnValue(["ja"]);
  expect(formatMoment(time)).toMatch(/^Jul 4, 2026,/);
});

test("the stored language is used from the start, and the document says which it is", async () => {
  localStorage.setItem("language", PSEUDO);
  await startLanguage();
  expect(currentLanguage()).toBe(PSEUDO);
  expect(document.documentElement).toMatchObject({ lang: PSEUDO, dir: "ltr" });
  expect(t("market.buy")).toMatch(/^⟦/);
});

test("without a stored language the browser decides, and a language that is not there is English", async () => {
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new Error("not allowed");
  });
  await startLanguage();
  expect(currentLanguage()).toBe("en");
  await loadTexts("xx");
  expect(currentLanguage()).toBe("en");
});

test("a language that cannot be loaded leaves the game in English", async () => {
  localStorage.setItem("language", PSEUDO);
  const pseudo = LANGUAGES[PSEUDO] as unknown as { load: () => Promise<never> };
  const load = vi.spyOn(pseudo, "load").mockRejectedValue(new Error("offline"));
  await startLanguage();
  expect(load).toHaveBeenCalled();
  expect(currentLanguage()).toBe("en");
});

test("another language is kept, and the page loads again", () => {
  const reload = vi.fn();
  setLanguage(PSEUDO, reload);
  expect(localStorage.getItem("language")).toBe(PSEUDO);
  expect(reload).toHaveBeenCalledOnce();
});

test("a sentence can hold elements, and marked names in it stay links", () => {
  const { container } = render(
    <Rich
      text="orders.previewOf"
      values={{ title: <strong>Now</strong>, preview: mark("good", "tea", "Tea") }}
    />,
  );
  expect(container.innerHTML).toMatch(
    /^<strong>Now<\/strong>: <a href="\/encyclopedia\/good\/tea"/,
  );
});

test("every text is used", () => {
  const source = sourceFiles("src")
    .map((file) => readFileSync(`src/${file}`, "utf8"))
    .join("\n");
  const used = new Set(source.match(/(?<=")[a-z]+\.\w+(?=")/g));
  const keys = Object.entries(en).flatMap(([area, texts]) =>
    Object.keys(texts).map((key) => `${area}.${key}`),
  );
  expect(keys.filter((key) => !used.has(key))).toEqual([]);
});
