// @vitest-environment node
import { readdirSync, readFileSync } from "node:fs";
import { join, relative, sep } from "node:path";
import { describe, expect, test } from "vitest";
import { checkAssets } from "./assets/check.ts";
import { pitch, sounds } from "./assets/sounds.ts";
import { sprites } from "./assets/sprites.ts";
import { tiles } from "./assets/tiles.ts";

const root = join(import.meta.dirname, "../public/assets");
const files = readdirSync(root, { recursive: true, withFileTypes: true })
  .filter((entry) => entry.isFile() && entry.name !== "LICENSES.md" && entry.name !== ".DS_Store")
  .map((entry) => relative(root, join(entry.parentPath, entry.name)).replaceAll(sep, "/"));
const manifest = JSON.parse(readFileSync(join(root, "manifest.json"), "utf8"));
const licences = readFileSync(join(root, "LICENSES.md"), "utf8");

describe("the asset directory", () => {
  test("has a licence entry for every file and a file for every logical name", () => {
    expect(checkAssets(files, manifest, licences)).toEqual([]);
  });

  test("has every visual and sound that the design asks for", () => {
    const names = Object.keys(manifest);
    const count = (prefix: string) => names.filter((name) => name.startsWith(prefix)).length;
    expect(count("sound.")).toBe(14);
    expect(count("effect.")).toBe(4);
    expect(count("music.")).toBe(2);
    expect(count("tile.")).toBe(12);
    for (const unit of ["infantry", "ranged", "cavalry", "artillery", "navy", "spy"]) {
      expect(names).toContain(`unit.${unit}.idle`);
    }
    const colours = JSON.parse(readFileSync(join(root, manifest["heraldry.colours"]), "utf8"));
    expect(new Set(Object.values(colours)).size).toBe(16);
  });
});

describe("checkAssets", () => {
  const row = (file: string, licence = "CC0 1.0") =>
    `| \`${file}\` | somewhere | someone | ${licence} |`;
  const good = [row("manifest.json"), row("a.png")].join("\n");

  test("accepts a complete directory", () => {
    expect(checkAssets(["manifest.json", "a.png"], { a: "a.png" }, good)).toEqual([]);
  });

  test.each([
    ["a file without a licence entry", ["b.png"], {}, good, "b.png has no licence entry"],
    ["a logical name without a file", [], { c: "c.png" }, good, "c has no file: c.png"],
    ["a file without a logical name", ["b.png"], {}, good, "b.png has no logical name"],
    [
      "a stale entry",
      [],
      {},
      `${good}\n${row("old.png")}`,
      "old.png has a licence entry but does not exist",
    ],
    ["a duplicate entry", [], {}, `${good}\n${row("a.png")}`, "a.png has two licence entries"],
    [
      "a licence that is not allowed",
      [],
      {},
      good.replace("CC0 1.0", "CC BY-NC 4.0"),
      "manifest.json has a licence that is not allowed: CC BY-NC 4.0",
    ],
    [
      "an entry without an author",
      [],
      {},
      good.replace("someone", ""),
      "manifest.json has a licence entry without a source or author",
    ],
  ])("reports %s", (_, more, names, text, problem) => {
    expect(
      checkAssets(["manifest.json", "a.png", ...more], { a: "a.png", ...names }, text),
    ).toContain(problem);
  });
});

describe("the generated files", () => {
  test.each([...tiles(), ...sprites()])("%s is up to date", (name, text) => {
    expect(readFileSync(join(root, name), "utf8"), "run `make assets`").toBe(text);
  });

  test.each([...sounds()])("%s is up to date and a sound WAV file", (name, bytes) => {
    const committed = readFileSync(join(root, name));
    expect(committed.length, "run `make assets`").toBe(bytes.length);
    expect(committed.subarray(0, 44).equals(bytes.subarray(0, 44))).toBe(true);
    const old = new DataView(committed.buffer, committed.byteOffset);
    const fresh = new DataView(bytes.buffer);
    let furthest = 0;
    let loudest = 0;
    for (let at = 44; at < bytes.length; at += 2) {
      const value = fresh.getInt16(at, true);
      loudest = Math.max(loudest, Math.abs(value));
      furthest = Math.max(furthest, Math.abs(value - old.getInt16(at, true)));
    }
    // The last digit of a sine may differ between processors, so allow a step of rounding.
    expect(furthest, "run `make assets`").toBeLessThanOrEqual(1);
    expect(loudest).toBeGreaterThan(20_000);
    expect(loudest).toBeLessThan(25_000);
  });

  test("the sounds stay small", () => {
    const total = [...sounds().values()].reduce((sum, bytes) => sum + bytes.length, 0);
    expect(total).toBeLessThan(1024 * 1024);
  });
});

test("music loops without a step in the sound", () => {
  for (const [name, bytes] of sounds()) {
    if (name.includes("music")) {
      const view = new DataView(bytes.buffer);
      const jump = Math.abs(view.getInt16(44, true) - view.getInt16(bytes.length - 2, true));
      expect(jump, name).toBeLessThan(3000);
    }
  }
});

test("pitch follows equal temperament", () => {
  expect(pitch("A4")).toBe(440);
  expect(pitch("A3")).toBe(220);
  expect(pitch("C4")).toBeCloseTo(261.63, 2);
});
