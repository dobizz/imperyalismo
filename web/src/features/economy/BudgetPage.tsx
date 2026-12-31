import { useSyncExternalStore } from "react";
import { t } from "../../i18n";
import { SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { formatMinutes } from "../technology/time";
import { formatMoney, formatMoneyChange } from "./amounts";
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
        <dt>{t("economy.state")}</dt>
        <dd className={stage === SolvencyStage.SOLVENT ? undefined : "blocked"}>
          {describeStage(stage)}
          {bankruptTick > 0 && <Countdown store={store} until={bankruptTick} />}
        </dd>
        <dt>{t("economy.money")}</dt>
        <dd>{formatMoney(money)}</dd>
        <dt>{t("economy.debt")}</dt>
        <dd>{formatMoney(debt)}</dd>
        <dt>{t("economy.creditLimit")}</dt>
        <dd>
          {formatMoney(creditLimit)}
          <p className="hint">{t("economy.withMoreDebtThanThisThe")}</p>
        </dd>
        <dt>{t("economy.averageIncome")}</dt>
        <dd>{t("economy.anHour", { income: formatMoney(income) })}</dd>
        <dt>{t("economy.lastMinute")}</dt>
        <dd>
          {formatMoneyChange(netOf(flows))}
          <FlowList flows={flows} />
        </dd>
      </dl>
      {waiting && (
        <p className="blocked">{t("economy.tooLittleMoneyFor", { orders: joined(waiting) })}</p>
      )}
    </>
  );
}

function Countdown({ store, until }: { store: MatchStore; until: number }) {
  // In whole minutes, so that it is drawn once a minute and not with every view.
  const minutes = useSyncExternalStore(store.subscribe, () =>
    Math.max(0, Math.ceil((until - (store.getState().view?.tick ?? until)) / TICKS_PER_MINUTE)),
  );
  return <p>{t("economy.bankruptInHMinUnlessThe", { time: formatMinutes(minutes) })}</p>;
}
