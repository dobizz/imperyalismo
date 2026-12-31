import { type ReactNode, useEffect, useId, useRef } from "react";
import { compareTexts, t } from "../../i18n";
import type { CausePoints, Relation } from "../../net/gen/imperyalismo/v1/server_pb";
import type { TreatyTerm } from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { View } from "../../net/view";
import type { Catalogue } from "../economy/catalogue";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import type { Diplomacy } from "./useDiplomacy";
import { type Direction, describeCause, describeTerm, type Names, signed } from "./words";

/** What every page of diplomacy gets. The parts of the view keep their identity while nothing changes in them. */
export interface PageProps
  extends Pick<
    View,
    | "relations"
    | "minorNations"
    | "treaties"
    | "contracts"
    | "obligations"
    | "warfare"
    | "embassies"
    | "economy"
    | "technology"
    | "peaceTalks"
    | "occupations"
    | "vassals"
    | "annexed"
    | "eliminated"
    | "congress"
    | "scoreboard"
  > {
  catalogue: Catalogue;
  nationName: (key: string) => string;
  /** The key of the player's nation. */
  own: string;
  /** The minute of the match, so that the pages are drawn once a minute and not with every view. */
  minute: number;
  diplomacy: Diplomacy;
  /** The provinces that the player knows as those of a nation, now. */
  provincesOf: (nation: string) => string[];
}

/** How long it is from a minute of the match to a tick: "2 h 5 min". */
export function timeTo(tick: number, minute: number): string {
  return formatMinutes(Math.max(1, Math.ceil(tick / TICKS_PER_MINUTE) - minute));
}

/** The other nations that players have, by name. */
export function othersOf({
  relations,
  minorNations,
  own,
  nationName,
}: Pick<PageProps, "relations" | "minorNations" | "own" | "nationName">): Readonly<Relation>[] {
  return [...relations.values()]
    .filter(({ nation }) => nation !== own && !minorNations.has(nation))
    .sort((a, b) => compareTexts(nationName(a.nation), nationName(b.nation)));
}

const COLUMNS: readonly (readonly [Direction, string])[] = [
  ["give", t("diplomacy.youGive")],
  ["get", t("diplomacy.youGet")],
  ["both", t("diplomacy.bothOfYou")],
];

/** The terms of a treaty by who gives them. `note` says how one stands. */
export function Terms({
  terms,
  note,
  ...names
}: Names & {
  terms: readonly TreatyTerm[];
  note?: ((position: number) => string) | undefined;
}) {
  const said = terms.map((term, position) => ({
    ...describeTerm(term, names),
    position,
    note: note?.(position),
  }));
  return (
    <dl className="facts">
      {COLUMNS.map(([direction, title]) => {
        const list = said.filter((one) => one.direction === direction);
        return (
          (list.length > 0 || direction !== "both") && (
            <div key={direction} className="fact-row">
              <dt>{title}</dt>
              <dd>
                {list.length === 0 && t("diplomacy.nothing")}
                <ul className="summary">
                  {list.map(({ words, note, position }) => (
                    <li key={position}>
                      {words}
                      {note && <span className="hint"> · {note}</span>}
                    </li>
                  ))}
                </ul>
              </dd>
            </div>
          )
        );
      })}
    </dl>
  );
}

/** Points with what caused them. */
export function Causes({ title, causes }: { title: string; causes: readonly CausePoints[] }) {
  if (causes.length === 0) {
    return null;
  }
  return (
    <ul className="summary" aria-label={title}>
      {causes.map(({ cause, points }) => (
        <li key={cause}>
          {t("diplomacy.causeOf", { cause: describeCause(cause), points: signed(points) })}
        </li>
      ))}
    </ul>
  );
}

/** A heading that gets the focus when a question below it goes with the button that had it. */
export function useFocusAfter(asking: boolean) {
  const heading = useRef<HTMLHeadingElement>(null);
  const asked = useRef(false);
  useEffect(() => {
    if (asked.current && !asking && document.activeElement === document.body) {
      heading.current?.focus();
    }
    asked.current = asking;
  }, [asking]);
  return heading;
}

/** Asks before something that cannot be taken back. The answer that changes nothing has the focus. */
export function Question({
  title,
  yes,
  no,
  danger = false,
  onYes,
  onNo,
  children,
}: {
  title: string;
  yes: string;
  no: string;
  danger?: boolean;
  onYes: () => void;
  onNo: () => void;
  children?: ReactNode;
}) {
  const id = useId();
  const safe = useRef<HTMLButtonElement>(null);
  useEffect(() => safe.current?.focus(), []);
  return (
    <fieldset className="notice stack" aria-describedby={id}>
      <legend>{title}</legend>
      <div id={id} className="stack">
        {children}
      </div>
      <div className="row">
        <button type="button" className={danger ? "button danger" : "button"} onClick={onYes}>
          {yes}
        </button>
        <button ref={safe} type="button" className="button quiet" onClick={onNo}>
          {no}
        </button>
      </div>
    </fieldset>
  );
}
