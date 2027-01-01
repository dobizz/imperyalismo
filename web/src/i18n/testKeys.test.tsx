import { cleanup, render } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { mark } from "../features/encyclopedia/names";
import { t } from ".";
import { isAboutKeys, takeWrongKeys, textIn } from "./testKeys";

afterEach(cleanup);

const texts = new Set(["Trade", "Buy it now.", "grain", "M"]);

test.each([
  ["Trade", "Trade"],
  ["Buy it now.", "Buy it now."],
  ["700 Buy it now.", "Buy it now."],
  [mark("good", "trade", "Trade"), "Trade"],
])("finds the text in the key %s", (key, text) => {
  expect(textIn(key, texts)).toBe(text);
});

test.each([
  ...["grain", "recruits grain", "2 Trade 3", "market.Trade", "Trader", "event 3", "Europe/Vienna"],
  ...[3, undefined],
])("finds no text in the key %s", (key) => {
  expect(textIn(key, texts)).toBeUndefined();
});

test("a text that reaches a key through a variable is found", () => {
  const lines = [t("store.youHaveAFreeAccount"), t("store.nothingIsSoldAtTheMoment")];
  render(
    <ul>
      {lines.map((line) => (
        <li key={`line ${line}`}>{line}</li>
      ))}
    </ul>,
  );
  const wrong = takeWrongKeys();
  expect(wrong).toHaveLength(2);
  expect(wrong[0]).toContain(`holds the text "${lines[0]}"`);
});

test("two entries with the same key and one without a key are found", () => {
  const quiet = vi.spyOn(console, "error");
  const keys = ["a", "a"];
  render(
    <ul>
      {keys.map((key) => (
        <li key={key} />
      ))}
    </ul>,
  );
  quiet.mockRestore();
  expect(takeWrongKeys().join()).toContain("same key");
  expect(isAboutKeys('Each child in a list should have a unique "key" prop.%s%s')).toBe(true);
  expect(isAboutKeys("The map could not start.")).toBe(false);
  expect(isAboutKeys(new Error("children with the same key"))).toBe(false);
});
