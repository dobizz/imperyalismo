import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { GovernancePage } from "../governance/GovernancePage";
import { type Governance, useGovernance } from "../governance/useGovernance";
import { Panel, PanelButton } from "../panel/Panel";
import type { PageOf } from "../panel/panels";
import type { Panels } from "../panel/usePanels";
import { BudgetPage } from "./BudgetPage";
import { useCatalogue } from "./catalogue";
import { ProvincePage } from "./ProvincePage";
import { StockPage } from "./StockPage";
import { useOrders } from "./useOrders";

type Page = PageOf<"economy">;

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
  const [first, setFirst] = useState<Page>("stock");
  const { show } = panels;
  const picked = useCallback(() => {
    setFirst("governance");
    show("economy");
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
    setFirst("stock");
    panels.show("");
    button.current?.focus();
  };
  return (
    <>
      <PanelButton panel="economy" panels={panels} button={button} />
      {panels.open === "economy" && (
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
          <span role="status">{governance.missed || t("economy.clickAProvinceOnTheMap")}</span>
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
            {t("economy.cancel")}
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
      panel="economy"
      {...{ page, setPage, close, store, bridge, names }}
      problem={orders.problem}
    >
      {page === "stock" && <StockPage economy={economy} catalogue={catalogue} />}
      {page === "provinces" && (
        <ProvincePage
          economy={economy}
          catalogue={catalogue}
          orders={orders}
          selected={province}
          select={setProvince}
          store={store}
        />
      )}
      {page === "budget" && <BudgetPage economy={economy} catalogue={catalogue} store={store} />}
      {page === "governance" && <GovernancePage {...{ store, economy, catalogue, governance }} />}
    </Panel>
  );
}
