/**
 * Messages with values, plurals and choices, in the part of the ICU message format that translators know:
 *
 *   "{name} has {count, plural, one {# unit} other {# units}}."
 *   "{side, select, buy {Buy at most at {price}.} other {Sell at least at {price}.}}"
 *
 * "=0" and the like are exact numbers in a plural, and "#" is the number. The names of the values are read from the text by
 * TypeScript, so a message that is used with a missing or wrong value does not pass the type check. For that, a branch must
 * never be a single word in braces: write the sentence in each branch, as translators need it anyway.
 */

type NameIn<Text extends string> = Text extends `${infer Name}, plural,${string}`
  ? Name extends `${string}${" " | "#" | "{"}${string}`
    ? never
    : `+${Name}`
  : Text extends `${infer Name},${string}`
    ? Plain<Name>
    : Plain<Text>;
type Plain<Name extends string> = Name extends `${string}${" " | "#" | "{" | ","}${string}` | ""
  ? never
  : Name;

/** The names of the values in a message, with a "+" before those that choose a plural. */
type NamesIn<Text extends string, Found = never> = Text extends `${string}{${infer Rest}`
  ? NamesIn<Rest, Found | (Rest extends `${infer Inside}}${string}` ? NameIn<Inside> : never)>
  : Found;

/** The values that a message needs. Numbers are written as the language does. */
export type ValuesOf<Text extends string, Value = string | number> = {
  readonly [Name in NamesIn<Text> as Name extends `+${infer Plural}`
    ? Plural
    : Name]: Name extends `+${string}` ? number : Value;
};

export type Part =
  | string
  | { readonly name: string }
  | {
      readonly name: string;
      readonly kind: "plural" | "select";
      readonly branches: ReadonlyMap<string, readonly Part[]>;
    }
  /** The number of the plural around it. */
  | { readonly hash: true };

/** Splits a message into its parts, or throws if it is not well formed. */
export function parse(text: string): readonly Part[] {
  let at = 0;
  const fail = (): never => {
    throw new Error(`broken message at ${at}: ${text}`);
  };
  const word = () => {
    const [, found = ""] = /^\s*([\w=]+)\s*/.exec(text.slice(at)) ?? fail();
    at += (/^\s*[\w=]+\s*/.exec(text.slice(at)) as RegExpExecArray)[0].length;
    return found;
  };
  const expect = (sign: string) => (text[at] === sign ? at++ : fail());

  function parts(inPlural: boolean, inBranch: boolean): Part[] {
    const found: Part[] = [];
    let plain = "";
    const end = () => {
      if (plain) {
        found.push(plain);
        plain = "";
      }
    };
    while (at < text.length) {
      const sign = text[at] as string;
      if (sign === "}") {
        if (!inBranch) {
          fail();
        }
        end();
        return found;
      }
      at++;
      if (sign === "#" && inPlural) {
        end();
        found.push({ hash: true });
      } else if (sign === "{") {
        end();
        found.push(value());
      } else {
        plain += sign;
      }
    }
    if (inBranch) {
      fail();
    }
    end();
    return found;
  }

  function value(): Part {
    const name = word();
    if (text[at] === "}") {
      at++;
      return { name };
    }
    expect(",");
    const kind = word();
    if (kind !== "plural" && kind !== "select") {
      return fail();
    }
    expect(",");
    const branches = new Map<string, readonly Part[]>();
    while (text[at] !== "}") {
      const branch = word();
      expect("{");
      branches.set(branch, parts(kind === "plural", true));
      expect("}");
      while (text[at] === " ") {
        at++;
      }
    }
    at++;
    return branches.has("other") ? { name, kind, branches } : fail();
  }

  return parts(false, false);
}

/** The names of the values in a message, sorted. Translations must have the same ones. */
export function namesOf(parts: readonly Part[]): string[] {
  const names = new Set<string>();
  const walk = (list: readonly Part[]) => {
    for (const part of list) {
      if (typeof part !== "string" && "name" in part) {
        names.add(part.name);
        if ("branches" in part) {
          part.branches.forEach(walk);
        }
      }
    }
  };
  walk(parts);
  return [...names].sort();
}

export interface Rules {
  readonly plural: (count: number) => string;
  readonly number: (value: number) => string;
}

/** The pieces of a message with its values in their places. Text that stands together is one piece. */
export function compose<Value>(
  parts: readonly Part[],
  values: Readonly<Record<string, Value>>,
  rules: Rules,
): (string | Value)[] {
  const pieces: (string | Value)[] = [];
  const add = (piece: string | Value) => {
    const last = pieces.at(-1);
    if (typeof piece === "string" && typeof last === "string") {
      pieces[pieces.length - 1] = last + piece;
    } else {
      pieces.push(piece);
    }
  };
  const walk = (list: readonly Part[], count: number) => {
    for (const part of list) {
      if (typeof part === "string") {
        add(part);
      } else if ("hash" in part) {
        add(rules.number(count));
      } else {
        const value = values[part.name] as Value;
        if ("branches" in part) {
          const { branches, kind } = part;
          const chosen =
            branches.get(kind === "plural" ? `=${value}` : String(value)) ??
            (kind === "plural" ? branches.get(rules.plural(Number(value))) : undefined) ??
            (branches.get("other") as readonly Part[]);
          walk(chosen, Number(value));
        } else {
          add(typeof value === "number" ? rules.number(value) : value);
        }
      }
    }
  };
  walk(parts, 0);
  return pieces;
}
