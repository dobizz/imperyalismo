/** Makes the pseudo-language from the English texts: "Buy {goods}" is "⟦Ɓüý {goods} ·····⟧". Values stay as they are. */
import type { Messages } from "./en";
import { type Part, parse } from "./message";

const PLAIN = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ";
/** None of these is a plain letter, so a plain letter on the screen is text that does not come from the translation files. */
const ACCENTED = Array.from("áƀçđéƒĝĥíĵķļɱñöþɋŕšţüṽŵẋýžÁƁÇĐÉƑĜĤÍĴĶĻṀÑÖÞɊŔŠŢÜṼŴẊÝŽ");

/** Translations are about a third longer than English. */
const LONGER = 0.35;

const accent = (text: string) =>
  Array.from(text, (letter) => ACCENTED[PLAIN.indexOf(letter)] ?? letter).join("");

/** Writes the parts again as a message, with other text in them. */
function write(parts: readonly Part[]): string {
  return parts
    .map((part) => {
      if (typeof part === "string") {
        return accent(part);
      }
      if ("hash" in part) {
        return "#";
      }
      if (!("branches" in part)) {
        return `{${part.name}}`;
      }
      const branches = [...part.branches].map(([name, inside]) => `${name} {${write(inside)}}`);
      return `{${part.name}, ${part.kind}, ${branches.join(" ")}}`;
    })
    .join("");
}

/** How much text a player sees at least, which is the shortest branch of each choice. */
function lengthOf(parts: readonly Part[]): number {
  return parts.reduce((sum, part) => {
    if (typeof part === "string") {
      return sum + part.length;
    }
    return "branches" in part ? sum + Math.min(...[...part.branches.values()].map(lengthOf)) : sum;
  }, 0);
}

export function pseudoText(text: string): string {
  const parts = parse(text);
  const more = Math.ceil(lengthOf(parts) * LONGER);
  // In words of up to eight signs, so that the lines break as they do in a language.
  const filling = Array.from({ length: Math.ceil(more / 9) }, (_, i) =>
    "·".repeat(Math.min(8, Math.max(1, more - 9 * i))),
  ).join(" ");
  return `⟦${write(parts)}${filling && ` ${filling}`}⟧`;
}

export function pseudo(messages: Messages): Messages {
  return Object.fromEntries(
    Object.entries(messages).map(([area, texts]) => [
      area,
      Object.fromEntries(Object.entries(texts).map(([key, text]) => [key, pseudoText(text)])),
    ]),
  ) as unknown as Messages;
}
