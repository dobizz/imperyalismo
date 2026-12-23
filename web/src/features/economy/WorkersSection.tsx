import { type FormEvent, useId, useState } from "react";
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
    <section aria-label="Workers">
      <h3>Workers</h3>
      <dl className="facts">
        <dt>Laborers</dt>
        <dd>{formatAmount(province.laborers)}</dd>
        <dt>Artisans</dt>
        <dd>{formatAmount(province.artisans)}</dd>
        <dt>Masters</dt>
        <dd>{formatAmount(province.masters)}</dd>
        <dt>Labour</dt>
        <dd>
          {formatAmount(labour)} a minute. {formatAmount(labourUsed)} was used in the last one.
        </dd>
      </dl>
      <p className={hunger === HungerStage.FED ? undefined : "blocked"}>
        {describeHunger(hunger)}
        {unfed > 0 && ` ${formatShare(unfed)} of their food was missing.`}
        {province.labourLostToHunger > 0n &&
          ` Without hunger they would do ${formatAmount(province.labourLostToHunger)} more labour.`}
      </p>
      {wanting > 0 && (
        <p className="blocked">
          Artisans and masters lacked {formatShare(wanting)} of their luxuries.
          {province.labourLostToWants > 0n &&
            ` With all of them they would do ${formatAmount(province.labourLostToWants)} more labour.`}
        </p>
      )}
      <TrainingOrder what="Artisans" training={province.artisanTraining} catalogue={catalogue} />
      <TrainingOrder what="Masters" training={province.masterTraining} catalogue={catalogue} />
      <TrainingForm province={province} catalogue={catalogue} orders={orders} />
    </section>
  );
}

function TrainingOrder({
  what,
  training,
  catalogue,
}: {
  what: string;
  training?: Training;
  catalogue: Catalogue;
}) {
  return (
    training && (
      <p className={isStuck(training.wait) ? "blocked" : undefined}>
        {what} still to train: {training.workers}.{" "}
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
    const accepted = await orders.send({
      case: "trainWorkers",
      value: {
        province: province.province,
        artisans: Number(wanted.artisans),
        masters: Number(wanted.masters),
      },
    });
    if (accepted) {
      setDraft({});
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
          {listAmounts(cost, catalogue)} each
        </p>
      )}
    </div>
  );
  return (
    <form className="stack" onSubmit={submit}>
      {field("artisans", "Laborers to train as artisans", catalogue.artisanCost)}
      {field("masters", "Artisans to train as masters", catalogue.masterCost)}
      <div className="row">
        <button type="submit" className="button quiet" aria-disabled={sent !== undefined}>
          Set training
        </button>
        {sent && (
          <span className="hint">
            Sent: {sent.artisans} artisans and {sent.masters} masters.
          </span>
        )}
      </div>
    </form>
  );
}
