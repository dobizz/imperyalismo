import { type FormEvent, useId, useState } from "react";
import { t } from "../../i18n";
import {
  HungerStage,
  type ProvinceEconomy,
  type Training,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { formatAmount, formatShare } from "./amounts";
import { type Catalogue, listAmounts } from "./catalogue";
import type { Orders } from "./useOrders";
import { describeHunger, describeWait, isStuck } from "./words";

/** The people of a province: how they are, what they do, and who is trained. */
export function WorkersSection({
  province,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  catalogue: Catalogue;
  orders: Orders;
}) {
  const { hunger, unfed, wanting, labour, labourUsed } = province;
  return (
    <section aria-label={t("economy.workers")}>
      <h3>{t("economy.workers")}</h3>
      <dl className="facts">
        <dt>{t("economy.laborers")}</dt>
        <dd>{formatAmount(province.laborers)}</dd>
        <dt>{t("economy.artisans")}</dt>
        <dd>{formatAmount(province.artisans)}</dd>
        <dt>{t("economy.masters")}</dt>
        <dd>{formatAmount(province.masters)}</dd>
        <dt>{t("economy.labour")}</dt>
        <dd>
          {t("economy.aMinuteWasUsedInThe", {
            labour: formatAmount(labour),
            labourUsed: formatAmount(labourUsed),
          })}
        </dd>
      </dl>
      <p className={hunger === HungerStage.FED ? undefined : "blocked"}>
        {describeHunger(hunger)}{" "}
        {unfed > 0 && t("economy.ofTheirFoodWasMissing", { share: formatShare(unfed) })}{" "}
        {province.labourLostToHunger > 0n &&
          t("economy.withoutHungerTheyWouldDoMore", {
            amount: formatAmount(province.labourLostToHunger),
          })}
      </p>
      {wanting > 0 && (
        <p className="blocked">
          {t("economy.artisansAndMastersLackedOfTheir", { share: formatShare(wanting) })}{" "}
          {province.labourLostToWants > 0n &&
            t("economy.withAllOfThemTheyWould", {
              amount: formatAmount(province.labourLostToWants),
            })}
        </p>
      )}
      <TrainingOrder
        text="economy.artisansStillToTrain"
        training={province.artisanTraining}
        catalogue={catalogue}
      />
      <TrainingOrder
        text="economy.mastersStillToTrain"
        training={province.masterTraining}
        catalogue={catalogue}
      />
      <TrainingForm province={province} catalogue={catalogue} orders={orders} />
    </section>
  );
}

function TrainingOrder({
  text,
  training,
  catalogue,
}: {
  text: "economy.artisansStillToTrain" | "economy.mastersStillToTrain";
  training?: Training;
  catalogue: Catalogue;
}) {
  return (
    training && (
      <p className={isStuck(training.wait) ? "blocked" : undefined}>
        {t(text, { workers: training.workers })}{" "}
        {describeWait(training.wait, training.missing, catalogue)}
      </p>
    )
  );
}

/** The most that the server takes. */
const MOST = 1000;

function TrainingForm({
  province,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  catalogue: Catalogue;
  orders: Orders;
}) {
  const id = useId();
  // What the player typed. Until then the fields show what is ordered, which goes down by itself.
  const [draft, setDraft] = useState<{ artisans?: string; masters?: string }>({});
  const ordered = {
    artisans: String(province.artisanTraining?.workers ?? 0),
    masters: String(province.masterTraining?.workers ?? 0),
  };
  const sent = orders.pending("trainWorkers").find((order) => order.province === province.province);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (sent) {
      return;
    }
    const wanted = { ...ordered, ...draft };
    const accepted = await orders.sendAndSee({
      case: "trainWorkers",
      value: {
        province: province.province,
        artisans: Number(wanted.artisans),
        masters: Number(wanted.masters),
      },
    });
    if (accepted) {
      // The player may have typed meanwhile.
      setDraft((now) => (now === draft ? {} : now));
    }
  }
  const field = (kind: "artisans" | "masters", label: string, cost: Catalogue["artisanCost"]) => (
    <div>
      <label htmlFor={`${id}-${kind}`}>{label}</label>
      <input
        id={`${id}-${kind}`}
        type="number"
        inputMode="numeric"
        required
        min={0}
        max={MOST}
        step={1}
        value={draft[kind] ?? ordered[kind]}
        aria-describedby={cost.length > 0 ? `${id}-${kind}-cost` : undefined}
        onChange={(event) => setDraft({ ...draft, [kind]: event.target.value })}
      />
      {cost.length > 0 && (
        <p id={`${id}-${kind}-cost`} className="hint">
          {t("economy.each", { cost: listAmounts(cost, catalogue) })}
        </p>
      )}
    </div>
  );
  return (
    <form className="stack" onSubmit={submit}>
      {field("artisans", t("economy.laborersToTrainAsArtisans"), catalogue.artisanCost)}
      {field("masters", t("economy.artisansToTrainAsMasters"), catalogue.masterCost)}
      <div className="row">
        <button type="submit" className="button quiet" aria-disabled={sent !== undefined}>
          {t("economy.setTraining")}
        </button>
        {sent && (
          <span className="hint">
            {t("economy.sentArtisansAndMasters", {
              artisans: sent.artisans ?? 0,
              masters: sent.masters ?? 0,
            })}
          </span>
        )}
      </div>
    </form>
  );
}
