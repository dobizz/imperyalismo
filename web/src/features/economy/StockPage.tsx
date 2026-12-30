import { compareTexts, t } from "../../i18n";
import type { Economy } from "../../net/view";
import { formatAmount, formatChange } from "./amounts";
import { type Catalogue, joined } from "./catalogue";
import { FlowList, netOf } from "./FlowList";
import { shortages } from "./shortages";

/** The goods of the nation, what became of them in the last minute, and what waits for more. */
export function StockPage({ economy, catalogue }: { economy: Economy; catalogue: Catalogue }) {
  const flows = [...economy.flows.values()];
  const short = shortages(economy, catalogue);
  const goods = new Set([
    ...economy.stock.keys(),
    ...flows.map(({ good }) => good),
    ...short.keys(),
  ]);
  goods.delete(""); // Money is in the budget.
  const rows = [...goods]
    .map((good) => ({ good, name: catalogue.good(good) }))
    .sort((a, b) => compareTexts(a.name, b.name));
  if (rows.length === 0) {
    return (
      <>
        <p>{t("economy.theNationHasNoGoods")}</p>
        <TransportSection transport={economy.transport} />
      </>
    );
  }
  return (
    <>
      <TransportSection transport={economy.transport} />
      <table>
        <caption>{t("economy.goodsAndHowTheyChangedIn")}</caption>
        <thead>
          <tr>
            <th scope="col">{t("economy.good")}</th>
            <th scope="col">{t("economy.inStock")}</th>
            <th scope="col">{t("economy.change")}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ good, name }) => {
            const own = flows.filter((flow) => flow.good === good);
            const waiting = short.get(good);
            return (
              <tr key={good}>
                <th scope="row">
                  {name}
                  <FlowList flows={own} />
                  {waiting && (
                    <p className="blocked">
                      {t("economy.tooLittleFor", { orders: joined(waiting) })}
                    </p>
                  )}
                </th>
                <td>{formatAmount(economy.stock.get(good) ?? 0n)}</td>
                <td>{formatChange(netOf(own))}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </>
  );
}

/** How full the wagons and ships were in the last minute. */
function TransportSection({ transport }: { transport: Economy["transport"] }) {
  if (!transport) {
    return null;
  }
  return (
    <section aria-label={t("economy.transport")}>
      <h3>{t("economy.transportToTheCapital")}</h3>
      <p>
        {t("economy.overLandOfCarriedInThe", {
          landUsed: formatAmount(transport.landUsed),
          land: formatAmount(transport.land),
        })}
      </p>
      <p>
        {t("economy.overSeaOfCarriedInThe", {
          seaUsed: formatAmount(transport.seaUsed),
          sea: formatAmount(transport.sea),
        })}
      </p>
    </section>
  );
}
