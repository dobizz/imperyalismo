import { useSyncExternalStore } from "react";
import type { MatchStore } from "../../net/matchStore";
import { formatAmount, formatMoney } from "../economy/amounts";
import { describeHour, HOURS, historyOf, hourOf, lastPrice } from "./history";
import { PriceChart } from "./PriceChart";
import { GoodSelect, type PageProps } from "./shared";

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
          <p>Last price: {formatMoney(last.price)}, the average of an hour.</p>
          <PriceChart history={history} name={name} />
          <table>
            <caption>
              {name} in the last {HOURS} hours. Hours without trades are left out.
            </caption>
            <thead>
              <tr>
                <th scope="col">Hour</th>
                <th scope="col">Average price</th>
                <th scope="col">Traded</th>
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
        <p>
          {name} was not traded in the last {HOURS} hours.
        </p>
      )}
      <p className="hint">
        Prices are what buyers paid for a unit, tariff included. Only trades between offers that
        were open to everyone count.
      </p>
    </>
  );
}
