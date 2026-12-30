// @vitest-environment node
import { expect, test } from "vitest";
import css from "./app.css?raw";

/** Returns a color of the light or dark theme as its relative luminance, as WCAG defines it. */
function luminance(name: string, theme: "light" | "dark"): number {
  const pair = css.match(new RegExp(`--${name}: light-dark\\(#(\\w{6}), #(\\w{6})\\)`));
  const hex = pair?.[theme === "light" ? 1 : 2];
  if (!hex) {
    throw new Error(`no color --${name}`);
  }
  const [r = 0, g = 0, b = 0] = [0, 2, 4].map((i) => {
    const c = Number.parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

test.each([
  ["text", "page", 4.5],
  ["muted", "page", 4.5],
  ["accent", "page", 4.5],
  ["error", "page", 4.5],
  ["on-accent", "accent", 4.5],
  ["line", "page", 3],
  ["guide", "page", 3],
])("%s on %s is readable in light and dark", (front, back, minimum) => {
  for (const theme of ["light", "dark"] as const) {
    const [low = 0, high = 0] = [luminance(front, theme), luminance(back, theme)].sort(
      (a, b) => a - b,
    );
    expect((high + 0.05) / (low + 0.05), theme).toBeGreaterThanOrEqual(minimum);
  }
});

test("no text has a size in pixels, so all of it follows what the player has set", () => {
  const sizes = css.match(/font(-size)?:[^;}]*;/g) ?? [];
  expect(sizes.length).toBeGreaterThan(10);
  expect(sizes.filter((size) => /\dpx/.test(size))).toEqual([]);
  // 200% must not cut a line off either.
  expect(css.match(/line-height:[^;]*px/g)).toBeNull();
});

test("the layout names the sides of text by its direction and not as left and right", () => {
  expect(
    css.match(/(text-align: (left|right)|(margin|padding|border)-(left|right):).*/g),
  ).toBeNull();
});
