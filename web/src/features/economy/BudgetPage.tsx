import { useSyncExternalStore } from "react";
import { SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { formatChange, formatMoney } from "./amounts";
import { type Catalogue, joined } from "./catalogue";
import { FlowList, netOf } from "./FlowList";
import { shortages } from "./shortages";
import { describeStage } from "./words";

/** The server runs 5 ticks a second. */
const TICKS_PER_MINUTE = 300;

/** The money of the nation, and whether it can pay its debts. */
export function BudgetPage({
  economy,
  catalogue,
  store,
}: {
  economy: Economy;
  catalogue: Catalogue;
  store: MatchStore;
}) {
  const { money, debt, income, creditLimit, stage, bankruptTick } = economy.finances;
  const flows = [...economy.flows.values()].filter(({ good }) => good === "");
  const waiting = shortages(economy, catalogue).get("");
  return (
    <>
      <dl className="facts">
        <dt>State</dt>
        <dd className={stage === SolvencyStage.SOLVENT ? undefined : "blocked"}>
          {describeStage(stage)}
          {bankruptTick > 0 && <Countdown store={store} until={bankruptTick} />}
        </dd>
        <dt>Money</dt>
        <dd>{formatMoney(money)}</dd>
        <dt>Debt</dt>
        <dd>{formatMoney(debt)}</dd>
        <dt>Credit limit</dt>
        <dd>
          {formatMoney(creditLimit)}
          <p className="hint">With more debt than this, the nation is insolvent.</p>
        </dd>
        <dt>Average income</dt>
        <dd>{formatMoney(income)} an hour</dd>
        <dt>Last minute</dt>
        <dd>
          {formatChange(netOf(flows))} ducats
          <FlowList flows={flows} />
        </dd>
      </dl>
      {waiting && <p className="blocked">Too little money for: {joined(waiting)}</p>}
    </>
  );
}

function Countdown({ store, until }: { store: MatchStore; until: number }) {
  // In whole minutes, so that it is drawn once a minute and not with every view.
  const minutes = useSyncExternalStore(store.subscribe, () =>
    Math.max(0, Math.ceil((until - (store.getState().view?.tick ?? until)) / TICKS_PER_MINUTE)),
  );
  return (
    <p>
      Bankrupt in {Math.floor(minutes / 60)} h {minutes % 60} min, unless the debt falls below the
      credit limit. Then all your open offers are cancelled, and as many of your goods are sold as
      it takes to pay the debt. If that is not enough, you lose the game.
    </p>
  );
}
