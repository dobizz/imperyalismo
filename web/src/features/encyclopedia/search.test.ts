import { expect, test } from "vitest";
import { newCatalogue } from "../economy/catalogue";
import { newRecords } from "./data";
import { linkedCatalogue } from "./linkedCatalogue";
import { entriesOf, fold, search } from "./search";
import { sentCatalogue, sentEncyclopedia } from "./testEncyclopedia";

const entries = entriesOf(
  linkedCatalogue(newCatalogue(sentCatalogue)),
  newRecords(sentEncyclopedia),
);
const found = (query: string) => search(entries, query).map(({ kind, key }) => `${kind}/${key}`);

test.each([
  ["Potosí", "potosi"],
  ["Đại Việt", "dai viet"],
  ["Kʼicheʼ", "kiche"],
  ["Salṭanat-i-Dehlī", "saltanat-i-dehli"],
  ["Ēxcān Tlahtōlōyān", "excan tlahtoloyan"],
  ["Straße, Łódź, Ærø", "strasse, lodz, aero"],
])("%s is found as %s", (name, words) => expect(fold(name)).toBe(words));

test("every good, nation, technology, event and topic is a page, in order of the names", () => {
  expect(entries.map(({ key }) => key)).toEqual([
    ...["arms", "curio", "lumber", "paper", "silver", "tea", "timber"],
    ...["viet", "mali"],
    ...["fine_saw", "steam_saw", "tales", "water_saw"],
    ...["quiet_year", "great_fair"],
    "great_wrong",
  ]);
});

test("finds names without their accents, and in any order of the words", () => {
  expect(found("POTOSI")).toEqual(["event/great_fair"]);
  expect(found("viet dai")).toEqual(["nation/viet"]);
  expect(found("saw")).toEqual([
    "technology/fine_saw",
    "technology/steam_saw",
    "technology/water_saw",
  ]);
  expect(found("zzz")).toEqual([]);
});

test("finds what the pages say, after what is in the name", () => {
  expect(found("scholars")).toEqual(["nation/mali"]);
  expect(found("djenne")).toEqual(["nation/mali"]);
  expect(found("le hien tong")).toEqual(["nation/viet"]);
  expect(found("wuyi")).toEqual(["good/tea"]);
  expect(found("griots")).toEqual(["nation/mali"]);
  expect(found("thin boards")).toEqual(["technology/fine_saw"]);
  expect(found("drank")).toEqual(["good/tea"]);
  expect(found("resisted")).toEqual(["topic/great_wrong"]);
  expect(found("merchants")).toEqual(["event/great_fair"]);
  expect(found("game")).toEqual(["event/great_fair"]);
  // Tea is in its own name, and "steam" has it too.
  expect(found("tea")).toEqual(["good/tea", "technology/steam_saw"]);
});
