/**
 * Runs in every test, see `setupFiles` in vite.config.ts, and fails one in which a text for players is the key of React, or a
 * part of it, and one in which React says that two entries of a list have the same key. It sees the key itself, so it does not
 * matter through which variables the text came there.
 */
import { afterEach, beforeEach, vi } from "vitest";
import { bare, heard } from "./testTexts";

const SEVERAL_WORDS = /\p{L}\S*\s.*\p{L}/su;
const CAPITAL = /\p{Lu}/u;

/**
 * The text that a key is, or that stands in it if the text has several words. A single word in a longer key may be something
 * else, such as the name of a player, and a small one is often a fixed key too: "grain" is a good, and its name in a sentence.
 */
export function textIn(key: unknown, texts: ReadonlySet<string>): string | undefined {
  if (typeof key !== "string") {
    return undefined;
  }
  const whole = bare(key).trim();
  if (CAPITAL.test(whole) && texts.has(whole)) {
    return whole;
  }
  return SEVERAL_WORDS.test(whole)
    ? [...texts].find((text) => SEVERAL_WORDS.test(text) && ` ${whole} `.includes(` ${text} `))
    : undefined;
}

/** Whether React complains about the keys of a list: two are the same, or one is missing. */
export const isAboutKeys = (message: unknown): boolean =>
  typeof message === "string" && /children with the same key|unique "key" prop/.test(message);

const found = new Set<string>();

/** What is wrong with the keys since the last call. */
export function takeWrongKeys(): string[] {
  const wrong = [...found];
  found.clear();
  return wrong;
}

// Every element of the client is made here.
vi.mock("#names/jsx-dev-runtime", async (original) => {
  const runtime = await original<typeof import("#names/jsx-dev-runtime")>();
  const jsxDEV: typeof runtime.jsxDEV = (type, props, key, ...rest) => {
    const text = textIn(key, heard);
    if (text !== undefined) {
      found.add(`The key "${key}" of React holds the text "${text}". Use a fixed key.`);
    }
    return runtime.jsxDEV(type, props, key, ...rest);
  };
  return { ...runtime, jsxDEV };
});

const log = console.error;
console.error = (...args: unknown[]) => {
  if (isAboutKeys(args[0])) {
    found.add(args.map(String).join(" "));
  }
  log(...args);
};

beforeEach(() => {
  found.clear();
});
afterEach(() => {
  const wrong = takeWrongKeys();
  if (wrong.length > 0) {
    throw new Error(wrong.join("\n"));
  }
});
