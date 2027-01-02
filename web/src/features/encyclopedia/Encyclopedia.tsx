import { useId, useMemo, useState } from "react";
import { t } from "../../i18n";
import { type Catalogue, useCatalogue } from "../economy/catalogue";
import { PageHeading } from "../lobby/PageHeading";
import { type Records, useRecords } from "./data";
import { KINDS, type Kind, plain, readPath } from "./names";
import { PAGES } from "./pages";
import { entriesOf, search } from "./search";
import { describeResults, KIND_NAMES, TITLE } from "./words";

/** Loads what the pages show once it is `wanted`, and keeps it, with what the player searched for. */
export function useEncyclopedia(wanted = true) {
  const { catalogue, ...names } = useCatalogue(wanted);
  const { records, ...more } = useRecords(wanted);
  const [query, setQuery] = useState("");
  return {
    // The catalogue is empty until it has loaded.
    content: records && catalogue.goods.length > 0 ? { catalogue, records } : undefined,
    failed: names.failed || more.failed,
    retry: () => {
      if (names.failed) {
        names.retry();
      }
      more.retry();
    },
    query,
    setQuery,
  };
}

interface Content {
  readonly catalogue: Catalogue;
  readonly records: Records;
}

/** The name of a page, or undefined if there is no such page. */
function nameOf(kind: Kind, key: string, { catalogue, records }: Content): string | undefined {
  switch (kind) {
    case "good":
      return records.goods.has(key) ? catalogue.good(key) : undefined;
    case "nation":
      return records.nations.has(key) ? records.nationName(key) : undefined;
    case "technology":
      return records.techs.has(key) ? catalogue.knowledge.tech(key) : undefined;
    case "event":
      return records.events.has(key) ? catalogue.history.event(key) : undefined;
    case "topic":
      return records.topics.has(key) ? records.topicName(key) : undefined;
  }
}

/** What an address of the encyclopedia shows: a page, or the index with the search. */
export function Encyclopedia({
  path,
  content,
  failed,
  retry,
  query,
  setQuery,
}: { path: string } & ReturnType<typeof useEncyclopedia>) {
  const { kind, key } = readPath(path) ?? { kind: undefined, key: undefined };
  const name = content && kind && key !== undefined && nameOf(kind, key, content);
  const heading =
    key === "" ? TITLE : name ? plain(name) : content ? t("encyclopedia.thereIsNoSuchPage") : TITLE;
  const Page = kind && PAGES[kind];
  return (
    <article className="page stack">
      <div>
        {/* The heading takes the focus on each page anew. */}
        <PageHeading key={path}>{heading}</PageHeading>
        {name && kind && <p className="hint">{KIND_NAMES[kind].one}</p>}
      </div>
      {!content && !failed && <p role="status">{t("encyclopedia.theEncyclopediaIsLoading")}</p>}
      {failed && (
        <div className="row" role="alert">
          {t("encyclopedia.theEncyclopediaCouldNotBeLoaded")}
          <button type="button" className="button quiet" onClick={retry}>
            {t("encyclopedia.tryAgain")}
          </button>
        </div>
      )}
      {content && key === "" && <Index {...{ content, query, setQuery }} />}
      {content && name && Page && <Page id={key ?? ""} {...content} />}
    </article>
  );
}

function Index({
  content: { catalogue, records },
  query,
  setQuery,
}: {
  content: Content;
  query: string;
  setQuery: (query: string) => void;
}) {
  const id = useId();
  const entries = useMemo(() => entriesOf(catalogue, records), [catalogue, records]);
  const wanted = query.trim();
  const found = wanted ? search(entries, wanted) : entries;
  return (
    <>
      <search>
        <label htmlFor={id}>{t("encyclopedia.search")}</label>
        <input
          id={id}
          type="search"
          autoComplete="off"
          spellCheck={false}
          value={query}
          aria-describedby={`${id}-hint`}
          onChange={(event) => setQuery(event.target.value)}
        />
        <p id={`${id}-hint`} className="hint">
          {t("encyclopedia.goodsNationsTechnologiesEventsAndTopics")}
        </p>
        <p role="status" className="message">
          {wanted && describeResults(wanted, found.length)}
        </p>
      </search>
      {KINDS.map((kind) => {
        const own = found.filter((entry) => entry.kind === kind);
        return (
          own.length > 0 && (
            <section key={kind} aria-labelledby={`${id}-${kind}`}>
              <h3 id={`${id}-${kind}`}>{KIND_NAMES[kind].many}</h3>
              <ul className="index">
                {own.map(({ key, name }) => (
                  <li key={key}>{name}</li>
                ))}
              </ul>
            </section>
          )
        );
      })}
    </>
  );
}
