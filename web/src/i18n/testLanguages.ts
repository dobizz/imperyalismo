/** Languages for tests, in which the words of two messages are alike in other places than in English. */
import { vi } from "vitest";
import { loadTexts } from ".";
import { en, type Messages } from "./en";
import { LANGUAGES, PSEUDO, SOURCE } from "./languages";
import { pseudo } from "./pseudo";

const changed = (change: (text: string, key: string) => string): Messages =>
  Object.fromEntries(
    Object.entries(en).map(([area, texts]) => [
      area,
      Object.fromEntries(
        Object.entries(texts).map(([name, text]) => [name, change(text, `${area}.${name}`)]),
      ),
    ]),
  ) as unknown as Messages;

/** Every text without values is the same word. */
export const ONE_WORD = changed((text) => (text.includes("{") ? text : "Word"));

/** What a test can be run in, each with its name. */
export const TEST_LANGUAGES: readonly (readonly [name: string, messages: Messages])[] = [
  ["the pseudo-language", pseudo(en)],
  // "Economy" on a button and "Economy" in a list are then two words.
  ["a language with other words for each text", changed((text, key) => `${text} <${key}>`)],
  ["a language with one word for all", ONE_WORD],
];

/** Uses these messages until `loadTexts(SOURCE)`. Texts that a module keeps from its start stay English. */
export async function loadMessages(messages: Messages): Promise<void> {
  const language = LANGUAGES[PSEUDO] as (typeof LANGUAGES)[string];
  const load = vi.spyOn(language, "load").mockResolvedValue(messages);
  await loadTexts(PSEUDO);
  load.mockRestore();
}

export const loadEnglish = () => loadTexts(SOURCE);
