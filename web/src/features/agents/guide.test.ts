import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { en } from "../../i18n/en";
import { SCOPES } from "./agents";

const guide = readFileSync("../docs/guides/mcp.md", "utf8");

/** All texts of the game, without the values that are put into them at their end or beginning. */
const texts = new Set(
  Object.values(en)
    .flatMap((group) => Object.values(group))
    .map((text) => text.replace(/^\{\w+\} | \{\w+\}$/g, "")),
);

test("the guide for players has the words of the pages in bold, and nothing else", () => {
  const bold = [...guide.matchAll(/\*\*(.+?)\*\*/g)].map(([, words]) => words ?? "");
  expect(bold.length).toBeGreaterThan(30);
  expect(bold.filter((words) => !texts.has(words))).toEqual([]);
});

test("the guide for players describes each scope as the page does", () => {
  for (const { scope, text } of SCOPES) {
    expect(guide).toContain(`| \`${scope}\` | **${text}** |`);
  }
});
