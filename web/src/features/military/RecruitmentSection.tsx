import { type FormEvent, useId, useState } from "react";
import {
  type ProvinceEconomy,
  type Recruitment,
  type UnitTerms,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Economy } from "../../net/view";
import { formatAmount, formatMoney } from "../economy/amounts";
import { type Catalogue, joined, listAmounts } from "../economy/catalogue";
import { Queue, QueueEntry } from "../economy/Queue";
import type { Orders } from "../economy/useOrders";
import { describeWait } from "../economy/words";
import { formatMinutes } from "../technology/time";

/** The recruitment queue of a province, and what there is to train. */
export function RecruitmentSection({
  province,
  terms,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  terms: Economy["unitTerms"];
  catalogue: Catalogue;
  orders: Orders;
}) {
  const { province: key, recruitment } = province;
  const ours = <T extends { province?: string }>(list: T[]) =>
    list.filter((o) => o.province === key);
  const added = ours(orders.pending("recruitUnit"));
  const moving = ours(orders.pending("moveRecruitment"));
  const leaving = ours(orders.pending("cancelRecruitment"));
  const name = catalogue.knowledge.unit;
  if (terms.length === 0) {
    return null; // A server that is older than the client says nothing about units.
  }
  return (
    <section aria-label="Units in training">
      <Queue
        title="Units in training"
        intro="New units appear in the town, and ships at the coast."
        empty={recruitment.length + added.length === 0 ? "No unit is being trained." : ""}
      >
        {recruitment.map((order, i) => (
          <QueueEntry
            key={order.id}
            order={order}
            name={name(order.unit)}
            verb="Train"
            words={waiting(order, catalogue)}
            place={i}
            last={i === recruitment.length - 1}
            leaving={leaving.some((o) => o.recruitment === order.id)}
            moving={moving.some((o) => o.recruitment === order.id)}
            move={(position) =>
              orders.send({
                case: "moveRecruitment",
                value: { province: key, recruitment: order.id, position },
              })
            }
            cancel={() =>
              orders.send({
                case: "cancelRecruitment",
                value: { province: key, recruitment: order.id },
              })
            }
          />
        ))}
        {added.map(({ unit = "" }, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: they have no number before the server answers.
          <li key={`sent ${i}`} className="hint">
            {name(unit)}: sent, not yet in the queue.
          </li>
        ))}
      </Queue>
      {recruitment.length > 0 && (
        <p className="hint">
          If you cancel a unit, its people go home and you get back the part of its cost for the
          training that is not done.
        </p>
      )}
      <RecruitForm {...{ province, terms, catalogue, orders }} />
    </section>
  );
}

function waiting({ wait, missing }: Recruitment, catalogue: Catalogue): string {
  return wait === WaitReason.WORKERS
    ? "Waits: the province has too few laborers to spare."
    : describeWait(wait, missing, catalogue);
}

function RecruitForm({
  province,
  terms,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  terms: Economy["unitTerms"];
  catalogue: Catalogue;
  orders: Orders;
}) {
  const id = useId();
  const [unit, setUnit] = useState("");
  const { knowledge, military } = catalogue;
  const ships = military.movement?.ships;
  const listed = terms.filter((one) => province.harbour || !ships?.has(one.unit));
  const chosen = listed.find((one) => one.unit === unit);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!chosen || chosen.locked) {
      return;
    }
    await orders.send({
      case: "recruitUnit",
      value: { province: province.province, unit: chosen.unit },
    });
  }
  return (
    <form className="stack" onSubmit={submit}>
      <div>
        <label htmlFor={id}>New unit</label>
        <select
          id={id}
          data-guide="unit"
          required
          value={chosen ? unit : ""}
          onChange={(event) => setUnit(event.target.value)}
        >
          <option value="">Choose a unit</option>
          {listed
            .map((one) => ({ ...one, name: knowledge.unit(one.unit) }))
            .sort((a, b) => Number(a.locked) - Number(b.locked) || a.name.localeCompare(b.name))
            .map(({ unit: key, name, locked }) => (
              <option key={key} value={key}>
                {locked ? `${name} (locked)` : name}
              </option>
            ))}
        </select>
        {!province.harbour && (
          <p className="hint">Ships are trained in provinces on a coast. This one has none.</p>
        )}
      </div>
      {chosen && <Terms terms={chosen} catalogue={catalogue} />}
      <div className="row">
        <button type="submit" className="button" data-guide="train" aria-disabled={chosen?.locked}>
          Train
        </button>
      </div>
    </form>
  );
}

function Terms({ terms, catalogue }: { terms: Readonly<UnitTerms>; catalogue: Catalogue }) {
  const { unit, cost, people, minutes, strength, locked } = terms;
  const type = catalogue.military.units.get(unit);
  const techs = type?.requires.map(catalogue.knowledge.tech) ?? [];
  return (
    <>
      {locked && (
        <p className="blocked">
          Locked: your nation needs {techs.length > 0 ? joined(techs) : "a technology"} for it.
        </p>
      )}
      <p>
        Costs {listAmounts(cost, catalogue)}, takes {formatAmount(people)} of the laborers and{" "}
        {formatMinutes(minutes)}. Its strength is {formatAmount(BigInt(strength))}.
      </p>
      {type && (
        <p className="hint">
          Upkeep: {formatMoney(type.upkeep)} and{" "}
          {joined([
            `${formatAmount(type.food)} food`,
            ...type.supplies.map((one) => listAmounts([one], catalogue)),
          ])}{" "}
          a minute.
        </p>
      )}
    </>
  );
}
