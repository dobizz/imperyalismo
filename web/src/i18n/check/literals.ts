/**
 * Finds the texts that stand in the source itself and not in the translation files. Used by literals.test.ts, which looks at
 * the source, and by testTexts.ts, which looks at the screen.
 */
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { parseAst } from "vite";

export interface Literal {
  /** The path from `src/`. */
  readonly file: string;
  readonly line: number;
  /** The kind of node, such as "JSXText". */
  readonly kind: string;
  /** A template has "{}" where its values are. */
  readonly text: string;
  /** Where it stands: the names of the nodes around it, the nearest first, up to the next function or statement. */
  readonly around: readonly string[];
  /** The function that it is given to, or the attribute, property or constructor that it is for. */
  readonly of: string;
  /** For the key of a text, what the text itself is given to, in the same way. */
  readonly textFor: string;
  /** For the key of a text, how the code compares the text or looks something up by it, such as "===". Empty if it does not. */
  readonly textAs: string;
}

interface Node {
  readonly type: string;
  readonly start: number;
  readonly end: number;
  readonly [key: string]: unknown;
}

const isNode = (value: unknown): value is Node =>
  typeof value === "object" && value !== null && typeof (value as Node).type === "string";

/** The files of the client that players get, without what is generated, the texts and the tests. */
export function sourceFiles(root: string): string[] {
  return readdirSync(root, { recursive: true, encoding: "utf8" })
    .map((path) => path.replaceAll("\\", "/"))
    .filter(
      (path) =>
        /\.tsx?$/.test(path) &&
        !/^(net\/gen|i18n)\//.test(path) &&
        !/(\.test\.tsx?$)|(^|\/)test[A-Z]\w*\.tsx?$/.test(path),
    )
    .sort();
}

const HAS_LETTER = /\p{L}/u;
/** What a type says is never shown. These only wrap a value. */
const WRAPS = new Set(["TSAsExpression", "TSSatisfiesExpression", "TSNonNullExpression"]);
const ENDS = /Statement$|Declaration$|Function|^VariableDeclarator$|^PropertyDefinition$/;

/** The nodes around a node, the nearest first, each with the name of the part that leads here. */
type Inside = readonly { readonly node: Node; readonly part: string }[];

/** Functions that compare what they are given with what they have, or find something by it. */
const LOOKS_UP = new Set(["includes", "indexOf", "lastIndexOf", "has", "get", "delete"]);

/** What is done with the text of `t(…)` itself, seen from its key: how it is compared, or empty. */
function comparison(inside: Inside): string {
  const from = inside.findIndex(({ node }) => node.type === "CallExpression");
  for (const { node, part } of inside.slice(from + 1)) {
    const isValue =
      WRAPS.has(node.type) ||
      node.type === "ParenthesizedExpression" ||
      node.type === "LogicalExpression" ||
      node.type === "TemplateLiteral" ||
      (node.type === "ConditionalExpression" && part !== "test") ||
      (node.type === "BinaryExpression" && node.operator === "+");
    if (isValue) {
      continue; // The text, or one with it in it, goes on from here.
    }
    if (node.type === "BinaryExpression") {
      return node.operator as string;
    }
    if (
      (node.type === "SwitchCase" && part === "test") ||
      (node.type === "SwitchStatement" && part === "discriminant")
    ) {
      return "switch";
    }
    if (
      (node.type === "MemberExpression" && part === "property") ||
      (node.type === "Property" && part === "key")
    ) {
      return "[]";
    }
    const { callee } = node;
    if (node.type === "CallExpression" && part === "arguments" && isNode(callee)) {
      const name = isNode(callee.property) ? (callee.property.name as string) : "";
      return LOOKS_UP.has(name) ? name : "";
    }
    return "";
  }
  return "";
}

export function literalsOf(file: string, source: string): Literal[] {
  const found: Literal[] = [];
  const textOf = (node: Node): string => {
    if (node.type === "Literal") {
      return typeof node.value === "string" ? node.value : "";
    }
    if (node.type === "TemplateLiteral") {
      return (node.quasis as { value: { cooked: string } }[])
        .map(({ value }) => value.cooked)
        .join("{}");
    }
    return node.type === "JSXText" ? (node.value as string).replace(/\s+/g, " ").trim() : "";
  };
  const wordOf = (node: unknown) => (isNode(node) ? source.slice(node.start, node.end) : "");
  const walk = (node: Node, inside: Inside) => {
    if (
      (node.type.startsWith("TS") && !WRAPS.has(node.type)) ||
      /^(Import|Export)All/.test(node.type)
    ) {
      return;
    }
    const text = textOf(node);
    const [parent] = inside;
    const isCode =
      node.type === "Literal" &&
      parent !== undefined &&
      (/^Import/.test(parent.node.type) ||
        parent.part === "source" ||
        parent.part === "key" ||
        parent.part === "test" ||
        parent.node.type === "BinaryExpression" ||
        parent.node.type === "MemberExpression");
    if (HAS_LETTER.test(text) && !isCode) {
      const near = inside.slice(
        0,
        Math.max(
          0,
          inside.findIndex((one) => ENDS.test(one.node.type)),
        ),
      );
      const [of = "", next = ""] = near
        .filter(
          (one) =>
            (/^(Call|New)Expression$/.test(one.node.type) && one.part === "arguments") ||
            /^(JSXAttribute|Property)$/.test(one.node.type),
        )
        .map(({ node: to }) =>
          // What is given to `super` is for the class above, such as "Error".
          isNode(to.callee) && to.callee.type === "Super"
            ? wordOf(
                inside.find((one) => /^Class(Declaration|Expression)$/.test(one.node.type))?.node
                  .superClass,
              )
            : wordOf(to.callee ?? to.name ?? to.key),
        );
      found.push({
        file,
        kind: node.type,
        line: source.slice(0, node.start).split("\n").length,
        text,
        around: near.map((one) => one.node.type),
        of,
        textFor: of === "t" ? next : "",
        textAs: of === "t" ? comparison(inside) : "",
      });
    }
    for (const [part, value] of Object.entries(node)) {
      for (const child of Array.isArray(value) ? value : [value]) {
        if (isNode(child)) {
          walk(child, [{ node, part }, ...inside]);
        }
      }
    }
  };
  const lang = file.endsWith("x") ? "tsx" : "ts";
  walk(parseAst(source, { lang }) as unknown as Node, []);
  return found;
}

export const allLiterals = (root: string): Literal[] =>
  sourceFiles(root).flatMap((file) => literalsOf(file, readFileSync(join(root, file), "utf8")));

/** Attributes that a player reads or hears. */
const READ =
  /^(title|alt|placeholder|label|summary|aria-(label|description|valuetext|roledescription|placeholder))$/;
/**
 * What these take is for the browser, the server or developers, whatever it looks like. It stands in the source, and no text
 * for players may go there.
 */
const CODE = new RegExp(
  `^(${[
    "t|className|id|htmlFor|rel|data-[\\w-]+|aria-(describedby|labelledby|controls|owns)|border|outline|d|viewBox|points|key|fontFamily",
    // The protocol: addresses, and the names and values of headers.
    "request|(.*\\.)?fetch|URL|URLSearchParams|WebSocket|Headers|(.*\\.)?headers\\.(get|has|set|append|delete)",
    "RegExp|\\w*Error|console\\.\\w+|(.*\\.)?(add|remove)EventListener|(Custom)?Event",
    "(.*\\.)?(local|session)Storage\\.(get|set|remove)Item",
    // What programs write and say, in the guide for agents.
    "asCode|asSaid|codes|tools|claude|codex|inspector",
    ".*\\.(querySelector(All)?|getElementById|matches|closest|matchMedia|getContext|test)",
  ].join("|")})$`,
  "s",
);
/** Two words, or one with a capital letter. */
const WORDS = /\p{L}{2,}[,:;]?\s+\p{L}{2,}|^\P{L}*\p{Lu}\p{Ll}/u;

/** Whether this can be a text for the player, so that it belongs in the translation files. */
export function isText({ kind, text, around, of }: Literal): boolean {
  if (kind === "JSXText" || READ.test(of)) {
    return true;
  }
  if (of === "" && around.includes("JSXExpressionContainer")) {
    return true; // A child of an element, also if it is one of two.
  }
  return !CODE.test(of) && WORDS.test(text);
}

/** Whether this is the key of a text for players that is used as something else, which a translation would break. */
export const isTextInCode = ({ textFor, textAs }: Literal): boolean =>
  textAs !== "" || CODE.test(textFor);

/** Whether the screen would show this as it is written here, if the code put it there by mistake. */
export const isShownAsIs = ({ of }: Literal): boolean => !CODE.test(of);
