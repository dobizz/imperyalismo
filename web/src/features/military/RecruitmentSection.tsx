import { type FormEvent, useId, useState } from "react";
import { compareTexts, t } from "../../i18n";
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
    <section aria-label={t("military.unitsInTraining")}>
      <Queue
        title={t("military.unitsInTraining")}
        intro={t("military.newUnitsAppearInTheTown")}
        empty={recruitment.length + added.length === 0 ? t("military.noUnitIsBeingTrained") : ""}
      >
        {recruitment.map((order, i) => (
          <QueueEntry
            key={order.id}
            order={order}
            name={name(order.unit)}
            earlier={t("military.trainEarlier", { name: name(order.unit) })}
            later={t("military.trainLater", { name: name(order.unit) })}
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
            {t("military.sentNotYetInTheQueue", { name: name(unit) })}
          </li>
        ))}
      </Queue>
      {recruitment.length > 0 && <p className="hint">{t("military.ifYouCancelAUnitIts")}</p>}
      <RecruitForm {...{ province, terms, catalogue, orders }} />
    </section>
  );
}

function waiting({ wait, missing }: Recruitment, catalogue: Catalogue): string {
  return wait === WaitReason.WORKERS
    ? t("military.waitsTheProvinceHasTooFew")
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
        <label htmlFor={id}>{t("military.newUnit")}</label>
        <select
          id={id}
          data-guide="unit"
          required
          value={chosen ? unit : ""}
          onChange={(event) => setUnit(event.target.value)}
        >
          <option value="">{t("military.chooseAUnit")}</option>
          {listed
            .map((one) => ({ ...one, name: knowledge.unit(one.unit) }))
            .sort((a, b) => Number(a.locked) - Number(b.locked) || compareTexts(a.name, b.name))
            .map(({ unit: key, name, locked }) => (
              <option key={key} value={key}>
                {locked ? t("military.lockedUnit", { name }) : name}
              </option>
            ))}
        </select>
        {!province.harbour && <p className="hint">{t("military.shipsAreTrainedInProvincesOn")}</p>}
      </div>
      {chosen && <Terms terms={chosen} catalogue={catalogue} />}
      <div className="row">
        <button type="submit" className="button" data-guide="train" aria-disabled={chosen?.locked}>
          {t("military.train")}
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
          {techs.length > 0
            ? t("military.lockedYourNationNeedsForIt", { technologies: joined(techs) })
            : t("military.lockedYourNationNeedsATechnology")}
        </p>
      )}
      <p>
        {t("military.costsTakesOfTheLaborersAnd", {
          cost: listAmounts(cost, catalogue),
          people: formatAmount(people),
          time: formatMinutes(minutes),
          strength: formatAmount(BigInt(strength)),
        })}
      </p>
      {type && (
        <p className="hint">
          {t("military.upkeepAMinute", {
            what: joined([
              formatMoney(type.upkeep),
              t("military.food", { amount: formatAmount(type.food) }),
              ...type.supplies.map((one) => listAmounts([one], catalogue)),
            ]),
          })}
        </p>
      )}
    </>
  );
}
