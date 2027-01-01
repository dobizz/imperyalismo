/** Writes the guide for players as a document, with the address of a game on the own computer. */
import { t } from "../../i18n";
import {
  type Block,
  type Connection,
  cellOf,
  guideFor,
  sentence,
  type Text,
  type Title,
  type Value,
} from "./guide";

const CONNECTION: Connection = {
  address: "http://localhost:8080/mcp",
  client: "imperyalismo-agent",
};

const ABOUT = `<!-- Written by \`make guide\`. Change web/src/i18n/en/guide.ts or web/src/features/agents/guide.ts instead. -->

> This is the page \`/agents/guide\` of the game, with the address of a game on your own computer. To set one up, see [agents on your own computer](mcp-local.md).`;

/** The anchor that a heading has on GitHub and in editors. */
const slugOf = (title: Title) =>
  t(title)
    .toLowerCase()
    .replace(/[^\w\s-]/g, "")
    .replaceAll(" ", "-");

function valueText(value: Value): string {
  switch (value.as) {
    case "code":
      return `\`${value.text}\``;
    case "said":
      return `“${value.text}”`;
    case "shown":
      return `**${join(value.words)}**`;
    case "page":
      return `**${value.text}**`;
    case "refusal":
      return `${value.status} \`${value.code}\``;
    case "part":
      return `[${t(value.name)}](#${slugOf(value.name)})`;
  }
}

function join(pieces: readonly (string | Value)[], write = valueText): string {
  return pieces.map((piece) => (typeof piece === "string" ? piece : write(piece))).join("");
}
const say = (text: Text) => join(sentence(text, CONNECTION));
const row = (cells: readonly string[]) => `| ${cells.join(" | ")} |`;
const fenced = (kind: string, lines: readonly string[]) =>
  [`\`\`\`${kind}`, ...lines, "```"].join("\n");

function write(block: Block): string {
  if ("p" in block) {
    return say(block.p);
  }
  if ("ul" in block) {
    return block.ul.map((text) => `- ${say(text)}`).join("\n");
  }
  if ("ol" in block) {
    return block.ol
      .map((item, i) => {
        const { text, inside } = typeof item === "string" ? { text: item, inside: [] } : item;
        const blocks = inside.map((one) => `\n\n${write(one)}`).join("");
        const end = inside.length > 0 ? "\n" : "";
        return `${i + 1}. ${say(text)}${blocks.replace(/\n(?=.)/g, "\n   ")}${end}`;
      })
      .join("\n");
  }
  if ("commands" in block) {
    return fenced("sh", block.commands);
  }
  if ("prompt" in block) {
    // Nothing is marked in it, because it is copied as it is.
    const bare = (value: Value) => ("text" in value ? value.text : "");
    return fenced(
      "text",
      block.prompt.map((line) => {
        const { mark, text } = typeof line === "string" ? { mark: "", text: line } : line;
        return mark + (text && join(sentence(text, CONNECTION), bare));
      }),
    );
  }
  return [
    row(block.head.map((title) => t(title))),
    row(block.head.map(() => "---")),
    ...block.rows.map((cells) => row(cells.map((cell) => join(cellOf(cell, CONNECTION))))),
  ].join("\n");
}

export const guideDocument = (): string =>
  `${[
    `# ${t("guide.title")}`,
    ABOUT,
    say("guide.youCanConnect"),
    ...guideFor(CONNECTION).flatMap(({ name, below, blocks }) => [
      `${below ? "###" : "##"} ${t(name)}`,
      ...blocks.map(write),
    ]),
  ].join("\n\n")}\n`;
