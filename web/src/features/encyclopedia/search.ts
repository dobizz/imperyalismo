import { compareTexts } from "../../i18n";
/** Finds pages by their names and by what they say. */
import type { Catalogue } from "../economy/catalogue";
import type { Records } from "./data";
import { type Kind, plain } from "./names";
import { describeTier } from "./words";

export interface Entry {
  readonly kind: Kind;
  readonly key: string;
  /** It opens the page. */
  readonly name: string;
  /** What the search compares, see [fold]. */
  readonly words: string;
  readonly text: string;
}

// Letters that Unicode does not split into a letter and a sign, but that many keyboards lack.
const LETTERS: Readonly<Record<string, string>> = {
  đ: "d",
  ð: "d",
  ø: "o",
  ł: "l",
  ı: "i",
  ß: "ss",
  æ: "ae",
  œ: "oe",
  þ: "th",
};

/** Writes a text without capitals, accents and apostrophes: "Potosí" is "potosi", and "Kʼicheʼ" is "kiche". */
export function fold(text: string): string {
  return plain(text)
    .normalize("NFD")
    .replace(/\p{M}|[ʼʻʿʾ'’‘`]/gu, "")
    .toLowerCase()
    .replace(/[đðøłıßæœþ]/g, (letter) => LETTERS[letter] as string);
}

/** Every page, each kind by name. */
export function entriesOf(catalogue: Catalogue, records: Records): Entry[] {
  const list = (
    kind: Kind,
    keys: Iterable<string>,
    name: (key: string) => string,
    text: (key: string) => readonly (string | undefined)[],
  ): Entry[] =>
    [...keys]
      .map((key) => ({
        kind,
        key,
        name: name(key),
        words: fold(name(key)),
        text: fold(text(key).join(" ")),
      }))
      .sort((a, b) => compareTexts(a.words, b.words));
  const { good, province, knowledge, history } = catalogue;
  const { goods, nations, techs, events, topics, nationName, topicName } = records;
  return [
    ...list("good", catalogue.goods, good, (key) => {
      const record = goods.get(key);
      return [
        record?.text,
        describeTier(record?.tier ?? ""),
        ...(record?.regions ?? []).map((r) => r.name),
      ];
    }),
    ...list("nation", nations.keys(), nationName, (key) => {
      const record = nations.get(key);
      return [
        record?.text,
        record?.explanation,
        record?.leaning?.reason,
        record?.culture,
        ...(record?.rulers ?? []).map((ruler) => ruler.name),
        ...(record?.provinces ?? []).map(province),
      ];
    }),
    ...list("technology", knowledge.techs.keys(), knowledge.tech, (key) => [
      techs.get(key)?.text,
      techs.get(key)?.explanation,
    ]),
    ...list("event", events.keys(), history.event, (key) => {
      const info = history.info(key);
      return [info?.text, info?.explanation, ...(info?.choices ?? []).map((choice) => choice.name)];
    }),
    ...list("topic", topics.keys(), topicName, (key) => [
      topics.get(key)?.text,
      topics.get(key)?.explanation,
    ]),
  ];
}

/** The pages that have every word of the query, those with all of them in the name first. */
export function search(entries: readonly Entry[], query: string): Entry[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  const named = (entry: Entry) => words.every((word) => entry.words.includes(word));
  const found = entries.filter((entry) =>
    words.every((word) => entry.words.includes(word) || entry.text.includes(word)),
  );
  return [...found.filter(named), ...found.filter((entry) => !named(entry))];
}
