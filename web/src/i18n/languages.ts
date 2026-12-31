/** The languages of the client. To add one, translate the files in `en/` and add a line here, see docs/design/architecture.md. */
import { en, type Messages } from "./en";

export interface Language {
  /** Its own name for itself. */
  readonly name: string;
  readonly dir: "ltr" | "rtl";
  readonly load: () => Promise<Messages>;
}

/** The language of the source, which every other one falls back to. */
export const SOURCE = "en";

/** English with accents and brackets, and longer, to find text that is not in the translation files and layouts that are too tight. */
export const PSEUDO = "en-XA";

export const LANGUAGES: Readonly<Record<string, Language>> = {
  [SOURCE]: { name: "English", dir: "ltr", load: async () => en },
  // The build for players leaves this out, also from its files.
  ...(import.meta.env.DEV && {
    [PSEUDO]: {
      name: "Pseudo-language",
      dir: "ltr",
      load: () => import("./pseudo").then(({ pseudo }) => pseudo(en)),
    },
  }),
};

/** The stored language if there is one, or else the first of the browser that the game has, also from another region. */
export function chooseLanguage(
  stored: string | null,
  wanted: readonly string[],
  available: readonly string[] = Object.keys(LANGUAGES),
): string {
  if (stored !== null && available.includes(stored)) {
    return stored;
  }
  // Nobody gets the pseudo-language without asking for it.
  const real = available.filter((tag) => tag !== PSEUDO);
  for (const tag of wanted) {
    const found =
      real.find((one) => one.toLowerCase() === tag.toLowerCase()) ??
      real.find((one) => one.split("-")[0] === tag.toLowerCase().split("-")[0]);
    if (found) {
      return found;
    }
  }
  return SOURCE;
}
