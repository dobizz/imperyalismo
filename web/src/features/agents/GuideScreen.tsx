import { Fragment } from "react";
import { Link } from "../../app/Link";
import { formatList, t } from "../../i18n";
import { explain, isRefusal } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { usePolled } from "../lobby/usePolled";
import { AGENTS_API, type Agents } from "./agents";
import {
  anchorOf,
  type Block,
  type Connection,
  cellOf,
  guideFor,
  type Part,
  sentence,
  type Text,
  type Value,
} from "./guide";

const PAUSE = 60_000;

/** How to connect an agent, with the address and the client ID of this server. */
export function GuideScreen() {
  const { data, error } = usePolled<Agents>(AGENTS_API, PAUSE);
  return (
    <>
      <PageHeading>{t("guide.title")}</PageHeading>
      {!data && error === undefined && <p role="status">{t("guide.loading")}</p>}
      {error !== undefined && (
        <p role="alert">
          {isRefusal(error) ? explain(error) : t("agents.theGameServerCannotBeReached")}
        </p>
      )}
      {data && !data.address && <p className="notice">{t("agents.switchedOff")}</p>}
      {data && <Guide connection={data} />}
    </>
  );
}

function Guide({ connection }: { connection: Connection }) {
  const parts = guideFor(connection);
  return (
    <div className="agent-guide">
      <p>
        <Sentence text="guide.youCanConnect" connection={connection} />
      </p>
      <section aria-labelledby="contents">
        <h3 id="contents">{t("guide.onThisPage")}</h3>
        <ul>
          {parts
            .filter(({ below }) => !below)
            .map(({ name }) => (
              <li key={name}>
                <a href={`#${anchorOf(name)}`}>{t(name)}</a>
              </li>
            ))}
        </ul>
      </section>
      {parts.map((part) => (
        <PartOf key={part.name} part={part} connection={connection} />
      ))}
    </div>
  );
}

function PartOf({ part, connection }: { part: Part; connection: Connection }) {
  const anchor = anchorOf(part.name);
  const Heading = part.below ? "h4" : "h3";
  return (
    <section aria-labelledby={anchor}>
      {/* The links to it put the focus here. */}
      <Heading id={anchor} tabIndex={-1}>
        {t(part.name)}
      </Heading>
      <Blocks blocks={part.blocks} connection={connection} />
    </section>
  );
}

interface BlocksProps {
  blocks: readonly Block[];
  connection: Connection;
}

function Blocks({ blocks, connection }: BlocksProps) {
  return blocks.map((block, i) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: the blocks of the guide have only their place.
    <BlockOf key={i} block={block} connection={connection} />
  ));
}

function BlockOf({ block, connection }: { block: Block; connection: Connection }) {
  const say = (text: Text) => <Sentence text={text} connection={connection} />;
  if ("p" in block) {
    return <p>{say(block.p)}</p>;
  }
  if ("ul" in block) {
    return (
      <ul>
        {block.ul.map((text) => (
          <li key={text}>{say(text)}</li>
        ))}
      </ul>
    );
  }
  if ("ol" in block) {
    return (
      <ol>
        {block.ol.map((item) => {
          const { text, inside } = typeof item === "string" ? { text: item, inside: [] } : item;
          return (
            <li key={text}>
              {say(text)}
              <Blocks blocks={inside} connection={connection} />
            </li>
          );
        })}
      </ol>
    );
  }
  if ("commands" in block) {
    return (
      <pre>
        <code translate="no">{block.commands.join("\n")}</code>
      </pre>
    );
  }
  if ("prompt" in block) {
    return (
      <pre>
        {block.prompt.map((line, i) => {
          const { mark, text } = typeof line === "string" ? { mark: "", text: line } : line;
          return (
            // biome-ignore lint/suspicious/noArrayIndexKey: some lines are empty, and they have only their place.
            <Fragment key={i}>
              {mark}
              {text && say(text)}
              {"\n"}
            </Fragment>
          );
        })}
      </pre>
    );
  }
  const label = t("guide.tableOf", { columns: formatList(block.head.map((title) => t(title))) });
  return (
    // biome-ignore lint/a11y/noNoninteractiveTabindex: the keyboard scrolls it on a small screen.
    <section className="wide" aria-label={label} tabIndex={0}>
      <table>
        <thead>
          <tr>
            {block.head.map((title) => (
              <th key={title} scope="col">
                {t(title)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {block.rows.map((row, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: the rows of the guide have only their place.
            <tr key={i}>
              {row.map((cell, column) => {
                const Cell = column === 0 ? "th" : "td";
                return (
                  <Cell key={block.head[column]} scope={column === 0 ? "row" : undefined}>
                    <Pieces of={cellOf(cell, connection)} />
                  </Cell>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

const Sentence = ({ text, connection }: { text: Text; connection: Connection }) => (
  <Pieces of={sentence(text, connection)} />
);

function Pieces({ of }: { of: readonly (string | Value)[] }) {
  return of.map((piece, i) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: the pieces of a sentence have only their place.
    <Fragment key={i}>{typeof piece === "string" ? piece : <ValueOf value={piece} />}</Fragment>
  ));
}

function ValueOf({ value }: { value: Value }) {
  switch (value.as) {
    case "code":
      return <code translate="no">{value.text}</code>;
    case "said":
      return (
        <q>
          <code translate="no">{value.text}</code>
        </q>
      );
    case "shown":
      return (
        <strong>
          <Pieces of={value.words} />
        </strong>
      );
    case "page":
      return <Link to={value.to}>{value.text}</Link>;
    case "refusal":
      return (
        <>
          {value.status} <code translate="no">{value.code}</code>
        </>
      );
    case "part":
      return <a href={`#${anchorOf(value.name)}`}>{t(value.name)}</a>;
  }
}
