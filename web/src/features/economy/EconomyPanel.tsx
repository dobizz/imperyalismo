import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { GovernancePage } from "../governance/GovernancePage";
import { type Governance, useGovernance } from "../governance/useGovernance";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { BudgetPage } from "./BudgetPage";
import { useCatalogue } from "./catalogue";
import { ProvincePage } from "./ProvincePage";
import { StockPage } from "./StockPage";
import { useOrders } from "./useOrders";

const NAME = "Economy";
const PAGES = ["Stock", "Provinces", "Budget", "Governance"] as const;
type Page = (typeof PAGES)[number];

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
  // The page to open on, which is another than the first only after a province was chosen on the map.
  const [first, setFirst] = useState<Page>("Stock");
  const { show } = panels;
  const picked = useCallback(() => {
    setFirst("Governance");
    show(NAME);
  }, [show]);
  const governance = useGovernance(store, bridge, picked);
  // Another panel means that the player has turned to something else.
  const { picking, stopPicking } = governance;
  useEffect(() => {
    if (picking && panels.open !== "") {
      stopPicking();
    }
  });
  if (!economy) {
    return null;
  }
  const close = () => {
    setFirst("Stock");
    panels.show("");
    button.current?.focus();
  };
  return (
    <>
      <PanelButton name={NAME} panels={panels} button={button} />
      {panels.open === NAME && (
        <Pages
          {...{ store, bridge, economy, close, first }}
          governance={{
            ...governance,
            pick: () => {
              panels.show("");
              governance.pick();
            },
          }}
        />
      )}
      {picking && panels.open === "" && (
        <span className="row">
          <span role="status">{governance.missed || "Click a province on the map."}</span>
          <button
            type="button"
            className="button quiet"
            // biome-ignore lint/a11y/noAutofocus: the button that started this is gone.
            autoFocus
            onClick={() => {
              stopPicking();
              button.current?.focus();
            }}
          >
            Cancel
          </button>
        </span>
      )}
    </>
  );
}

function Pages({
  store,
  bridge,
  economy,
  close,
  first,
  governance,
}: {
  store: MatchStore;
  bridge: EventBridge;
  economy: Economy;
  close: () => void;
  first: Page;
  governance: Governance;
}) {
  const [page, setPage] = useState<Page>(first);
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
          store={store}
        />
      )}
      {page === "Budget" && <BudgetPage economy={economy} catalogue={catalogue} store={store} />}
      {page === "Governance" && <GovernancePage {...{ store, economy, catalogue, governance }} />}
    </Panel>
  );
}
