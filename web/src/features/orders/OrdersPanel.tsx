import { useRef } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { useCatalogue } from "../economy/catalogue";
import { useNations } from "../lobby/useNations";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { useParts } from "../panel/useParts";
import { BuilderPage } from "./BuilderPage";
import { ReservesPage } from "./ReservesPage";
import { RulesPage } from "./RulesPage";
import type { PageProps } from "./shared";
import { PAGES, useStandingOrders } from "./useStandingOrders";

const NAME = t("orders.standingOrders");

const PARTS = ["nation", "standingOrders", "economy", "relations", "minorNations"] as const;

type Shown = Omit<PageProps, "catalogue" | "nationName"> & {
  store: MatchStore;
  bridge: EventBridge;
  close: () => void;
};

/** A button that opens the reserves and rules of the nation over the map. */
export function OrdersPanel({
  store,
  bridge,
  panels,
}: {
  store: MatchStore;
  bridge: EventBridge;
  panels: Panels;
}) {
  const parts = useParts(store, PARTS);
  const orders = useStandingOrders(store);
  const button = useRef<HTMLButtonElement>(null);
  if (!parts?.standingOrders || !parts.economy) {
    return null;
  }
  const open = panels.open === NAME;
  const close = () => {
    orders.forget();
    panels.show("");
    button.current?.focus();
  };
  const { nation: own, standingOrders: standing, economy, relations, minorNations, minute } = parts;
  const shown = { own, standing, economy, relations, minorNations, minute };
  return (
    <>
      <PanelButton name={NAME} panels={panels} button={button} />
      {open && <Pages {...{ ...shown, store, bridge, orders, close }} />}
      {/* The answer to an order can come after the panel has closed. */}
      {!open && orders.problem && <span role="alert">{orders.problem}</span>}
    </>
  );
}

function Pages({ bridge, close, store, ...parts }: Shown) {
  const { catalogue, ...names } = useCatalogue();
  const { nationName } = useNations();
  const { page, setPage, problem } = parts.orders;
  const props = { ...parts, store, catalogue, nationName };
  return (
    <Panel {...{ title: NAME, pages: PAGES, page, setPage, close, store, bridge, names, problem }}>
      {page === t("orders.rules") && <RulesPage {...props} />}
      {page === t("orders.writeARule") && <BuilderPage {...props} />}
      {page === t("orders.reserves") && <ReservesPage {...props} />}
    </Panel>
  );
}
