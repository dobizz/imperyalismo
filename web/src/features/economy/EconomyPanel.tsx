import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { PageHeading } from "../lobby/PageHeading";
import { BudgetPage } from "./BudgetPage";
import { useCatalogue } from "./catalogue";
import { ProvincePage } from "./ProvincePage";
import { StockPage } from "./StockPage";
import { useOrders } from "./useOrders";

const PAGES = ["Stock", "Provinces", "Budget"] as const;

/** A button that opens the economy of the player's nation over the map. It shows once there is one. */
export function EconomyPanel({ store, bridge }: { store: MatchStore; bridge: EventBridge }) {
  // Only this part of the view, which keeps its identity in most of the five views a second.
  const economy = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.economy ?? null,
  );
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  if (!economy) {
    return null;
  }
  const close = () => {
    setOpen(false);
    button.current?.focus();
  };
  return (
    <>
      <button
        type="button"
        ref={button}
        className="button quiet"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        Economy
      </button>
      {open && <Panel store={store} bridge={bridge} economy={economy} close={close} />}
    </>
  );
}

function Panel({
  store,
  bridge,
  economy,
  close,
}: {
  store: MatchStore;
  bridge: EventBridge;
  economy: Economy;
  close: () => void;
}) {
  const [page, setPage] = useState<(typeof PAGES)[number]>("Stock");
  const [province, setProvince] = useState("");
  const { catalogue, failed, retry } = useCatalogue();
  const orders = useOrders(store);
  const stale = useSyncExternalStore(store.subscribe, () => store.getState().stale);
  const waiting = useSyncExternalStore(store.subscribe, () => store.getState().pending.length > 0);
  useMapOff(bridge);
  useEscape(close);
  return (
    <section className="panel stack" aria-labelledby="economy-title">
      <div className="row">
        <div id="economy-title" className="grow">
          <PageHeading>Economy</PageHeading>
        </div>
        <button type="button" className="button quiet" onClick={close}>
          Close
        </button>
      </div>
      <fieldset className="row">
        <legend className="unseen">Show</legend>
        {PAGES.map((name) => (
          <button
            key={name}
            type="button"
            className="button quiet"
            aria-pressed={page === name}
            onClick={() => setPage(name)}
          >
            {name}
          </button>
        ))}
      </fieldset>
      {stale && <p className="notice">There is no connection. This is what was last known.</p>}
      {failed && (
        <div className="row" role="alert">
          The names and costs could not be loaded.
          <button type="button" className="button quiet" onClick={retry}>
            Try again
          </button>
        </div>
      )}
      {/* Read out when they change. Nothing else in the panel is, because it changes by itself. */}
      <p role="status" className="hint message">
        {waiting ? "Sent. Waiting for the server…" : ""}
      </p>
      {orders.problem && <p role="alert">{orders.problem}</p>}
      {page === "Stock" && <StockPage economy={economy} catalogue={catalogue} />}
      {page === "Provinces" && (
        <ProvincePage
          economy={economy}
          catalogue={catalogue}
          orders={orders}
          selected={province}
          select={setProvince}
        />
      )}
      {page === "Budget" && <BudgetPage economy={economy} catalogue={catalogue} store={store} />}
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
