import { type FormEvent, useId, useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { EventQuestion, HistoricalEvent } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { Names } from "../diplomacy/words";
import { useCatalogue } from "../economy/catalogue";
import { type Orders, useOrders } from "../economy/useOrders";
import { Sources } from "../encyclopedia/Sources";
import { type Details, matchApi } from "../lobby/lobby";
import { useNations } from "../lobby/useNations";
import { usePolled } from "../lobby/usePolled";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { formatTicks, yearText } from "../technology/time";
import { choiceName, type EventEffect, type EventInfo } from "./catalogue";
import { describeEffect } from "./words";

export const HISTORY = t("history.history");
const PAGES = [t("history.decisions"), t("history.pastEvents")] as const;
/** How long a match lasts never changes, so it is rarely asked for again. */
const PAUSE = 600_000;
const NONE: readonly never[] = [];

/** A button that opens the historical events of the player's nation over the map, and says how many wait for a decision. */
export function HistoryPanel({
  match,
  store,
  bridge,
  panels,
}: {
  match: string;
  store: MatchStore;
  bridge: EventBridge;
  panels: Panels;
}) {
  const known = useSyncExternalStore(store.subscribe, () => store.getState().view !== null);
  // It keeps its identity in most of the five views a second.
  const events = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.historicalEvents ?? null,
  );
  const orders = useOrders(store);
  const button = useRef<HTMLButtonElement>(null);
  if (!known) {
    return null;
  }
  const open = panels.open === HISTORY;
  const close = () => {
    orders.forget();
    panels.show("");
    button.current?.focus();
  };
  const questions = events?.questions ?? NONE;
  const happened = events?.happened ?? NONE;
  return (
    <>
      <PanelButton name={HISTORY} panels={panels} button={button} waiting={questions.length} />
      {open && <Pages {...{ match, store, bridge, questions, happened, orders, close }} />}
      {/* The answer to an order can come after the panel has closed. */}
      {!open && orders.problem && <span role="alert">{orders.problem}</span>}
    </>
  );
}

function Pages({
  match,
  store,
  bridge,
  questions,
  happened,
  orders,
  close,
}: {
  match: string;
  store: MatchStore;
  bridge: EventBridge;
  questions: readonly EventQuestion[];
  happened: readonly HistoricalEvent[];
  orders: Orders;
  close: () => void;
}) {
  const [page, setPage] = useState<(typeof PAGES)[number]>(t("history.decisions"));
  const { catalogue, ...loading } = useCatalogue();
  const { nationName } = useNations();
  const { data } = usePolled<Details>(matchApi(match), PAUSE);
  const names = { catalogue, nationName };
  const [done, setDone] = useState("");
  const message = useRef<HTMLParagraphElement>(null);
  const decided = (words: string) => {
    setDone(words);
    message.current?.focus(); // The form that had the focus is gone.
  };
  const days = data?.duration_days;
  const past = happened.filter(({ event }) => !questions.some((q) => q.event === event));
  return (
    <Panel
      {...{ title: HISTORY, pages: PAGES, page, setPage, close, store, bridge, names: loading }}
      problem={orders.problem}
    >
      <p ref={message} role="status" tabIndex={-1}>
        {done}
      </p>
      {page === t("history.decisions") &&
        (questions.length > 0 ? (
          questions.map((question) => (
            <Decision key={question.event} {...{ question, names, orders, store, decided }} />
          ))
        ) : (
          <p>{t("history.noEventWaitsForADecision")}</p>
        ))}
      {page === t("history.pastEvents") && past.length === 0 && (
        <p>{t("history.yourNationKnowsOfNoEvent")}</p>
      )}
      {page === t("history.pastEvents") &&
        past
          .toReversed()
          .map((event) => (
            <PastEvent
              key={event.event}
              {...{ event, names }}
              year={days === undefined ? undefined : catalogue.knowledge.year(event.tick, days)}
            />
          ))}
    </Panel>
  );
}

/** An event that waits, with a form for the answer. */
function Decision({
  question,
  names,
  orders,
  store,
  decided,
}: {
  question: EventQuestion;
  names: Names;
  orders: Orders;
  store: MatchStore;
  /** Told once the server has accepted the decision. */
  decided: (words: string) => void;
}) {
  const id = useId();
  const [choice, setChoice] = useState("");
  const { event, choices, defaultChoice, deadlineTick } = question;
  const info = names.catalogue.history.info(event);
  const left = useSyncExternalStore(store.subscribe, () =>
    formatTicks(deadlineTick - (store.getState().view?.tick ?? 0)),
  );
  const sent = orders.pending("chooseEvent").some((order) => order.event === event);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!choice || sent) {
      return;
    }
    if (await orders.send({ case: "chooseEvent", value: { event, choice } })) {
      const name = names.catalogue.history.event(event);
      decided(t("history.youDecidedOn", { name, choice: choiceName(info, choice) }));
    }
  };
  return (
    <section aria-labelledby={id}>
      <h3 id={id}>{names.catalogue.history.event(event)}</h3>
      <Story info={info} names={names} />
      <form className="stack" onSubmit={submit}>
        <fieldset className="stack">
          <legend>{t("history.whatDoesYourNationDo")}</legend>
          {choices.map((key) => (
            <div key={key}>
              <label>
                <input
                  type="radio"
                  name={id}
                  value={key}
                  checked={choice === key}
                  onChange={() => setChoice(key)}
                  aria-describedby={`${id}-${key}`}
                />{" "}
                {choiceName(info, key)}
              </label>
              <div id={`${id}-${key}`} className="hint">
                {key === defaultChoice && <p>{t("history.thisAppliesIfYouDoNot")}</p>}
                <Effects
                  effects={info?.choices.find((c) => c.key === key)?.effects}
                  names={names}
                />
              </div>
            </div>
          ))}
        </fieldset>
        <p>
          {t("history.timeLeftAfterThatAppliesBy", {
            left,
            choice: choiceName(info, defaultChoice),
          })}
        </p>
        <div className="row">
          <button type="submit" className="button" disabled={!choice} aria-disabled={sent}>
            {t("history.decide")}
          </button>
          <span className="hint">{t("history.aDecisionCannotBeChanged")}</span>
        </div>
      </form>
    </section>
  );
}

function PastEvent({
  event: { event, choice, byDefault },
  names,
  year,
}: {
  event: HistoricalEvent;
  names: Names;
  year: number | undefined;
}) {
  const id = useId();
  const name = names.catalogue.history.event(event);
  const info = names.catalogue.history.info(event);
  const chosen = info?.choices.find(({ key }) => key === choice);
  return (
    <section aria-labelledby={id}>
      <h3 id={id}>
        {year === undefined
          ? name
          : t("history.eventInYear", { event: name, year: yearText(year) })}
      </h3>
      {choice && (
        <p>
          <strong>
            {t(byDefault ? "history.youDidNotDecideInTime" : "history.yourDecision", {
              choice: choiceName(info, choice),
            })}
          </strong>
        </p>
      )}
      <details>
        <summary>{t("history.readAboutIt")}</summary>
        <div className="stack">
          <Story info={info} names={names} />
          {chosen && <Effects effects={chosen.effects} names={names} />}
        </div>
      </details>
    </section>
  );
}

/** The text of an event as it is, where the game differs from it, what happens at once, and the sources. */
function Story({ info, names }: { info: EventInfo | undefined; names: Names }) {
  if (!info) {
    return <p>{t("history.theTextIsLoading")}</p>;
  }
  return (
    <>
      <p>{info.text}</p>
      {info.explanation && <p className="hint">{info.explanation}</p>}
      {info.effects.length > 0 && (
        <div>
          <p>{t("history.inTheMatchWhateverIsDecided")}</p>
          <Effects effects={info.effects} names={names} />
        </div>
      )}
      <details>
        <summary>{t("history.sources")}</summary>
        <Sources sources={info.sources} />
      </details>
    </>
  );
}

/** What an event or a choice changes in the match. */
export function Effects({
  effects,
  names,
}: {
  effects?: readonly EventEffect[] | undefined;
  names: Names;
}) {
  if (!effects) {
    return null;
  }
  if (effects.length === 0) {
    return <p>{t("history.nothingElseChangesInTheMatch")}</p>;
  }
  return (
    <ul>
      {effects.map((effect) => {
        const words = describeEffect(effect, names);
        return <li key={words}>{words}</li>;
      })}
    </ul>
  );
}
