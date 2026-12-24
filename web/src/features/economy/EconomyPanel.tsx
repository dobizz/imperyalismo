import { useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { BudgetPage } from "./BudgetPage";
import { useCatalogue } from "./catalogue";
import { ProvincePage } from "./ProvincePage";
import { StockPage } from "./StockPage";
import { useOrders } from "./useOrders";

const NAME = "Economy";
const PAGES = ["Stock", "Provinces", "Budget"] as const;

/** A button that opens the economy of the player's nation over the map. It shows once there is one. */
export function EconomyPanel({
  store,
  bridge,
  panels,
}: {
  store: MatchStore;
  bridge: EventBridge;
  panels: Panels;
}) {
  // Only this part of the view, which keeps its identity in most of the five views a second.
  const economy = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.economy ?? null,
  );
  const button = useRef<HTMLButtonElement>(null);
  if (!economy) {
    return null;
  }
  const close = () => {
    panels.show("");
    button.current?.focus();
  };
  return (
    <>
      <PanelButton name={NAME} panels={panels} button={button} />
      {panels.open === NAME && (
        <Pages store={store} bridge={bridge} economy={economy} close={close} />
      )}
    </>
  );
}

function Pages({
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
  const { catalogue, ...names } = useCatalogue();
  const orders = useOrders(store);
  return (
    <Panel
      {...{ title: NAME, pages: PAGES, page, setPage, close, store, bridge, names }}
      problem={orders.problem}
    >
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
    </Panel>
  );
}
