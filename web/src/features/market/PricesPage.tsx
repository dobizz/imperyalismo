import { useSyncExternalStore } from "react";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { formatAmount, formatMoney } from "../economy/amounts";
import { describeHour, HOURS, historyOf, hourOf, lastPrice } from "./history";
import { PriceChart } from "./PriceChart";
import { GoodSelect, type PageProps, ReferencePrice } from "./shared";

/** What a good cost in each of the last 48 hours. */
export function PricesPage({
  market,
  catalogue,
  goods,
  good,
  setGood,
  store,
}: PageProps & { good: string; setGood: (good: string) => void; store: MatchStore }) {
  // It changes once an hour, so nothing is drawn again with every view.
  const hour = useSyncExternalStore(store.subscribe, () =>
    hourOf(store.getState().view?.tick ?? 0),
  );
  const shown = good || goods.find((key) => lastPrice(market, key)) || goods[0] || "";
  const history = historyOf(market, shown, hour);
  const last = lastPrice(market, shown);
  const name = catalogue.good(shown);
  return (
    <>
      <GoodSelect {...{ goods, catalogue, good: shown, setGood }} />
      {last && history.some(Boolean) ? (
        <>
          <p>{t("market.lastPriceTheAverageOfAn", { price: formatMoney(last.price) })}</p>
          <PriceChart history={history} name={name} />
          <table>
            <caption>{t("market.inTheLastHoursHoursWithout", { name, hours: HOURS })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("market.hour")}</th>
                <th scope="col">{t("market.averagePrice")}</th>
                <th scope="col">{t("market.traded")}</th>
              </tr>
            </thead>
            <tbody>
              {history
                .flatMap((price, i) => (price ? [{ price, ago: HOURS - 1 - i }] : []))
                .reverse()
                .map(({ price, ago }) => (
                  <tr key={price.hourTick}>
                    <th scope="row">{describeHour(ago)}</th>
                    <td>{formatAmount(price.price)}</td>
                    <td>{formatAmount(price.quantity)}</td>
                  </tr>
                ))}
            </tbody>
          </table>
        </>
      ) : (
        <>
          <p>{t("market.wasNotTradedInTheLast", { name, hours: HOURS })}</p>
          <ReferencePrice {...{ catalogue, good: shown }} />
        </>
      )}
      <p className="hint">{t("market.pricesAreWhatBuyersPaidFor")}</p>
    </>
  );
}
