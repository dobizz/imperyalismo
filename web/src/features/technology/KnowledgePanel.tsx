import { useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import type { Espionage, Technology } from "../../net/view";
import { useCatalogue } from "../economy/catalogue";
import { type Orders, useOrders } from "../economy/useOrders";
import { SpiesPage } from "../espionage/SpiesPage";
import { type Details, matchApi } from "../lobby/lobby";
import { useNations } from "../lobby/useNations";
import { usePolled } from "../lobby/usePolled";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { TechnologiesPage } from "./TechnologiesPage";
import { yearText } from "./time";

const NAME = t("technology.knowledge");
const PAGES = [t("technology.technologies"), t("technology.spies")] as const;
/** How long a match lasts never changes, so it is rarely asked for again. */
const PAUSE = 600_000;

/** A button that opens the technologies and spies of the player's nation over the map. */
export function KnowledgePanel({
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
  // Only these parts of the view, which keep their identity in most of the five views a second.
  const technology = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.technology ?? null,
  );
  const espionage = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.espionage ?? null,
  );
  const orders = useOrders(store);
  const button = useRef<HTMLButtonElement>(null);
  if (!technology || !espionage) {
    return null;
  }
  const open = panels.open === NAME;
  const close = () => {
    orders.forget();
    panels.show("");
    button.current?.focus();
  };
  return (
    <>
      <PanelButton name={NAME} panels={panels} button={button} />
      {open && <Pages {...{ match, store, bridge, technology, espionage, orders, close }} />}
      {/* The answer to an order can come after the panel has closed. */}
      {!open && orders.problem && <span role="alert">{orders.problem}</span>}
    </>
  );
}

function Pages({
  match,
  store,
  bridge,
  technology,
  espionage,
  orders,
  close,
}: {
  match: string;
  store: MatchStore;
  bridge: EventBridge;
  technology: Technology;
  espionage: Espionage;
  orders: Orders;
  close: () => void;
}) {
  const [page, setPage] = useState<(typeof PAGES)[number]>(t("technology.technologies"));
  const { catalogue, ...names } = useCatalogue();
  const { nationName } = useNations();
  const { data } = usePolled<Details>(matchApi(match), PAUSE);
  const days = data?.duration_days;
  const year = useSyncExternalStore(store.subscribe, () => {
    const tick = store.getState().view?.tick;
    return tick === undefined || days === undefined
      ? undefined
      : catalogue.knowledge.year(tick, days);
  });
  // Every other nation of the match has a way to trade with it, also if it is closed. No spy goes to a minor one, or to one that has lost.
  const market = useSyncExternalStore(store.subscribe, () => store.getState().view?.market);
  const minors = useSyncExternalStore(store.subscribe, () => store.getState().view?.minorNations);
  const lost = useSyncExternalStore(store.subscribe, () => store.getState().view?.eliminated);
  const rivals = [...(market?.partners.keys() ?? [])].filter(
    (nation) => !minors?.has(nation) && !lost?.has(nation),
  );
  return (
    <Panel
      {...{ title: NAME, pages: PAGES, page, setPage, close, store, bridge, names }}
      problem={orders.problem}
    >
      {year !== undefined && <p>{t("technology.itIsTheYear", { year: yearText(year) })}</p>}
      {page === t("technology.technologies") && (
        <TechnologiesPage
          {...{ technology, catalogue, year, orders }}
          reports={espionage.reports}
        />
      )}
      {page === t("technology.spies") && (
        <SpiesPage
          {...{ espionage, technology, catalogue, nationName, rivals, year, orders, store }}
        />
      )}
    </Panel>
  );
}
