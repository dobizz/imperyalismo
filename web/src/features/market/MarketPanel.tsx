import { useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { compareTexts, t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import type { Economy, Market } from "../../net/view";
import { useCatalogue } from "../economy/catalogue";
import { useNations } from "../lobby/useNations";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { OfferForm } from "./OfferForm";
import { OffersPage } from "./OffersPage";
import { OwnPage } from "./OwnPage";
import { PartnersPage } from "./PartnersPage";
import { PricesPage } from "./PricesPage";
import { type Page, type Trading, useTrading } from "./useTrading";

const NAME = t("market.market");
const PAGES: readonly Page[] = [
  t("market.offers"),
  t("market.yourOffers"),
  t("market.newOffer"),
  t("market.prices"),
  t("market.partners"),
];

/** A button that opens the world market over the map. It shows once there is one. */
export function MarketPanel({
  store,
  bridge,
  panels,
}: {
  store: MatchStore;
  bridge: EventBridge;
  panels: Panels;
}) {
  // Only these parts of the view, which keep their identity in most of the five views a second.
  const market = useSyncExternalStore(store.subscribe, () => store.getState().view?.market ?? null);
  const economy = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.economy ?? null,
  );
  const inDefault = useSyncExternalStore(store.subscribe, () =>
    [...(store.getState().view?.contracts.values() ?? [])].some((c) => c.pays && c.defaulted),
  );
  const trading = useTrading(store);
  const button = useRef<HTMLButtonElement>(null);
  if (!market || !economy) {
    return null;
  }
  const open = panels.open === NAME;
  const close = () => {
    trading.forget();
    panels.show("");
    button.current?.focus();
  };
  return (
    <>
      <PanelButton name={NAME} panels={panels} button={button} />
      {open && <Pages {...{ store, bridge, market, economy, inDefault, trading, close }} />}
      {/* The answer to an order can come after the panel has closed. */}
      {!open && trading.problem && <span role="alert">{trading.problem}</span>}
    </>
  );
}

function Pages({
  store,
  bridge,
  market,
  economy,
  inDefault,
  trading,
  close,
}: {
  store: MatchStore;
  bridge: EventBridge;
  market: Market;
  economy: Economy;
  inDefault: boolean;
  trading: Trading;
  close: () => void;
}) {
  const { catalogue, ...names } = useCatalogue();
  const { nationName } = useNations();
  const [good, setGood] = useState("");
  const { page, setPage, problem } = trading;
  // Without the catalogue there are still the goods that the player's nation and the market have.
  const keys = new Set([
    ...catalogue.goods,
    ...economy.stock.keys(),
    ...[...market.offers.values(), ...market.prices.values()].map((entry) => entry.good),
  ]);
  const goods = [...keys].sort((a, b) => compareTexts(catalogue.good(a), catalogue.good(b)));
  const shared = { market, catalogue, nationName, goods, trading };
  return (
    <Panel {...{ title: NAME, pages: PAGES, page, setPage, close, store, bridge, names, problem }}>
      {page === t("market.offers") && <OffersPage {...shared} good={good} setGood={setGood} />}
      {page === t("market.yourOffers") && <OwnPage {...shared} store={store} />}
      {page === t("market.newOffer") && <OfferForm {...shared} {...{ economy, inDefault }} />}
      {page === t("market.prices") && (
        <PricesPage {...shared} good={good} setGood={setGood} store={store} />
      )}
      {page === t("market.partners") && <PartnersPage {...shared} store={store} />}
    </Panel>
  );
}
