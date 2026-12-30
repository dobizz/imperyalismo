import type { TestProject } from "vitest/node";
import { allLiterals, isShownAsIs } from "./literals";

declare module "vitest" {
  export interface ProvidedContext {
    /** The words of the source that are not in the translation files, for testTexts.ts. */
    literals: readonly string[];
  }
}

/** Reads the source once, and not for every file of tests. */
export default function setup(project: TestProject): void {
  const pieces = allLiterals("src")
    .filter(isShownAsIs)
    .flatMap(({ text }) => text.split("{}"))
    .map((piece) => piece.trim())
    .filter((piece) => /\p{L}{2}/u.test(piece));
  project.provide("literals", [...new Set(pieces)].sort());
}
