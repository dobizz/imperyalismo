import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { en } from "../../i18n/en";
import { guideDocument } from "./testGuideDocument";

// The tests of the server compare the document with its tools, limits and refusals. The page has the same content, so what
// they prove holds for players too.
test("the document for players says what the page says. If not, run `make guide`", async () => {
  await expect(guideDocument()).toMatchFileSnapshot("../../../../docs/guides/mcp.md");
});

test("the page for developers names only words of the game in bold", () => {
  const document = readFileSync("../docs/guides/mcp-local.md", "utf8");
  const texts = new Set<string>(Object.values(en).flatMap((group) => Object.values(group)));
  const bold = [...document.matchAll(/\*\*(.+?)\*\*/g)].map(([, words]) => words ?? "");
  expect(bold.length).toBeGreaterThan(1);
  expect(bold.filter((words) => !texts.has(words))).toEqual([]);
});
