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
    .sort((a, b) => a.name.localeCompare(b.name));
  if (rows.length === 0) {
    return <p>The nation has no goods.</p>;
  }
  return (
    <table>
      <caption>Goods, and how they changed in the last minute</caption>
      <thead>
        <tr>
          <th scope="col">Good</th>
          <th scope="col">In stock</th>
          <th scope="col">Change</th>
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
                {waiting && <p className="blocked">Too little for: {joined(waiting)}</p>}
              </th>
              <td>{formatAmount(economy.stock.get(good) ?? 0n)}</td>
              <td>{formatChange(netOf(own))}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
