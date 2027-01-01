import { type ReactNode, type RefObject, useEffect, useId, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { PageHeading } from "../lobby/PageHeading";
import {
  PAGES,
  type PageOf,
  type PanelKey,
  pageGuide,
  pageName,
  panelGuide,
  panelName,
} from "./panels";
import type { Panels } from "./usePanels";

/** The button in the match bar that opens a panel and closes it again. */
export function PanelButton({
  panel,
  panels,
  button,
  waiting = 0,
}: {
  panel: PanelKey;
  panels: Panels;
  /** How many things in the panel wait for an answer of the player. */
  waiting?: number;
  /** Gets the focus back when the panel closes. */
  button: RefObject<HTMLButtonElement | null>;
}) {
  const open = panels.open === panel;
  const name = panelName(panel);
  return (
    <button
      type="button"
      ref={button}
      className="button quiet"
      aria-expanded={open}
      data-guide={panelGuide(panel)}
      aria-label={waiting > 0 ? t("panel.waitingForYou", { name, waiting }) : undefined}
      onClick={() => panels.show(open ? "" : panel)}
    >
      {name}
      {waiting > 0 && ` (${waiting})`}
    </button>
  );
}

/** A panel over the map with pages, and what every panel says about the connection and the orders. */
export function Panel<Key extends PanelKey>({
  panel,
  page,
  setPage,
  close,
  store,
  bridge,
  names,
  problem,
  children,
}: {
  panel: Key;
  page: PageOf<Key>;
  setPage: (page: PageOf<Key>) => void;
  close: () => void;
  store: MatchStore;
  bridge: EventBridge;
  /** Whether the catalogue could not be loaded, and how to try again. */
  names: { readonly failed: boolean; readonly retry: () => void };
  /** Why the last order did not work, or empty. */
  problem: string;
  children: ReactNode;
}) {
  const id = useId();
  const pages: readonly PageOf<Key>[] = PAGES[panel];
  const stale = useSyncExternalStore(store.subscribe, () => store.getState().stale);
  const waiting = useSyncExternalStore(store.subscribe, () => store.getState().pending.length > 0);
  useMapOff(bridge);
  useEscape(close);
  return (
    <section className="panel stack" aria-labelledby={id}>
      <div className="row">
        <div id={id} className="grow">
          <PageHeading>{panelName(panel)}</PageHeading>
        </div>
        <button type="button" className="button quiet" onClick={close}>
          {t("panel.close")}
        </button>
      </div>
      <fieldset className="row">
        <legend className="unseen">{t("panel.show")}</legend>
        {pages.map((one) => (
          <button
            key={one}
            type="button"
            className="button quiet"
            aria-pressed={page === one}
            data-guide={pageGuide(one)}
            onClick={() => setPage(one)}
          >
            {pageName(one)}
          </button>
        ))}
      </fieldset>
      {stale && <p className="notice">{t("panel.thereIsNoConnectionThisIs")}</p>}
      {names.failed && (
        <div className="row" role="alert">
          {t("panel.theNamesAndCostsCouldNot")}
          <button type="button" className="button quiet" onClick={names.retry}>
            {t("panel.tryAgain")}
          </button>
        </div>
      )}
      {/* Read out when they change. Nothing else in the panel is, because it changes by itself. */}
      <p role="status" className="hint message">
        {waiting ? t("panel.sentWaitingForTheServer") : ""}
      </p>
      {problem && <p role="alert">{problem}</p>}
      {children}
    </section>
  );
}

/** The map must not move while the player types or scrolls here. */
function useMapOff(bridge: EventBridge) {
  useEffect(() => {
    const controller = new AbortController();
    const off = () => bridge.emit("inputEnabled", false);
    off();
    bridge.on("ready", off, controller.signal); // A map that is still loading did not hear it.
    return () => {
      controller.abort();
      bridge.emit("inputEnabled", true);
    };
  }, [bridge]);
}

function useEscape(close: () => void) {
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        close();
      }
    };
    window.addEventListener("keydown", listener);
    return () => window.removeEventListener("keydown", listener);
  });
}
