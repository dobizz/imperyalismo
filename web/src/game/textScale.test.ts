import { afterEach, expect, test } from "vitest";
import { textScale } from "./textScale";

afterEach(() => document.documentElement.removeAttribute("style"));

test("follows the size of the text that the player has set", () => {
  expect(textScale()).toBe(1);
  document.documentElement.style.fontSize = "32px";
  expect(textScale()).toBe(2);
});
