import { type FormEvent, useId, useState } from "react";
import { compareTexts, t } from "../../i18n";
import type { ProvinceEconomy } from "../../net/gen/imperyalismo/v1/server_pb";
import { AboutNames } from "../encyclopedia/NameLink";
import { formatMoney } from "./amounts";
import { type Catalogue, listAmounts } from "./catalogue";
import { Queue, QueueEntry } from "./Queue";
import type { Orders } from "./useOrders";
import { describeWait, describeWork, nameWithGood } from "./words";

/** The construction queue of a province. */
export function ConstructionSection({
  province,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  catalogue: Catalogue;
  orders: Orders;
}) {
  const { province: key, queue, slots, freeSlots } = province;
  const ours = <T extends { province?: string }>(list: T[]) =>
    list.filter((o) => o.province === key);
  const added = ours(orders.pending("queueBuilding"));
  const moving = ours(orders.pending("moveConstruction"));
  const leaving = ours(orders.pending("cancelConstruction"));
  return (
    <section aria-label={t("economy.construction")}>
      <Queue
        title={t("economy.construction")}
        empty={queue.length + added.length === 0 ? t("economy.nothingIsBeingBuilt") : ""}
        intro={t("economy.ofPlacesForBuildingsAreFree", { freeSlots, slots })}
      >
        {queue.map((order, i) => (
          <QueueEntry
            key={order.id}
            order={order}
            name={nameWithGood(order, catalogue)}
            earlier={t("economy.buildEarlier", { name: nameWithGood(order, catalogue) })}
            later={t("economy.buildLater", { name: nameWithGood(order, catalogue) })}
            words={describeWait(order.wait, order.missing, catalogue)}
            place={i}
            last={i === queue.length - 1}
            leaving={leaving.some((o) => o.construction === order.id)}
            moving={moving.some((o) => o.construction === order.id)}
            move={(position) =>
              orders.send({
                case: "moveConstruction",
                value: { province: key, construction: order.id, position },
              })
            }
            cancel={() =>
              orders.send({
                case: "cancelConstruction",
                value: { province: key, construction: order.id },
              })
            }
          />
        ))}
        {added.map(({ building = "", good = "" }, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: they have no number before the server answers.
          <li key={`sent ${i}`} className="hint">
            {t("economy.sentNotYetInTheQueue", {
              name: nameWithGood({ building, good }, catalogue),
            })}
          </li>
        ))}
      </Queue>
      {queue.length > 0 && <p className="hint">{t("economy.ifYouCancelAnOrderYou")}</p>}
      <AddForm province={province} catalogue={catalogue} orders={orders} />
    </section>
  );
}

function AddForm({
  province,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  catalogue: Catalogue;
  orders: Orders;
}) {
  const id = useId();
  const [building, setBuilding] = useState("");
  const [good, setGood] = useState("");
  // The server says what there is a place for. The choice can go away while the player looks at it.
  const choice = province.canBuild.find((option) => option.building === building);
  const goods = choice?.goods ?? [];
  const chosenGood = goods.includes(good) ? good : (goods[0] ?? "");
  const info = choice && catalogue.info(choice.building);
  if (province.freeSlots === 0) {
    return <p className="blocked">{t("economy.nothingCanBeAddedBecauseEvery")}</p>;
  }
  if (province.canBuild.length === 0) {
    return <p className="blocked">{t("economy.thisProvinceHasNoPlaceFor")}</p>;
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!choice) {
      return;
    }
    const accepted = await orders.send({
      case: "queueBuilding",
      value: { province: province.province, building: choice.building, good: chosenGood },
    });
    if (accepted) {
      setBuilding("");
    }
  }
  return (
    <form className="stack" onSubmit={submit}>
      <div>
        <label htmlFor={`${id}-building`}>{t("economy.newBuilding")}</label>
        <select
          id={`${id}-building`}
          data-guide="building"
          required
          value={choice ? building : ""}
          onChange={(event) => setBuilding(event.target.value)}
        >
          <option value="">{t("economy.chooseABuilding")}</option>
          {province.canBuild
            .map((option) => ({ key: option.building, name: catalogue.building(option.building) }))
            .sort((a, b) => compareTexts(a.name, b.name))
            .map(({ key, name }) => (
              <option key={key} value={key}>
                {name}
              </option>
            ))}
        </select>
        <p className="hint">{t("economy.onlyWhatThisProvinceHasA")}</p>
      </div>
      {goods.length > 1 && (
        <div>
          <label htmlFor={`${id}-good`}>{t("economy.goodToExtract")}</label>
          <select
            id={`${id}-good`}
            value={chosenGood}
            onChange={(event) => setGood(event.target.value)}
          >
            {goods.map((key) => (
              <option key={key} value={key}>
                {catalogue.good(key)}
              </option>
            ))}
          </select>
          <AboutNames text={catalogue.good(chosenGood)} />
        </div>
      )}
      {info && (
        <p>
          {t("economy.costsAndTakesUpkeepAMinute", {
            cost: listAmounts(info.cost, catalogue),
            minutes: info.minutes,
            work: describeWork(info.work, chosenGood, catalogue),
            upkeep: formatMoney(info.upkeep),
          })}
        </p>
      )}
      <div className="row">
        <button type="submit" className="button" data-guide="build">
          {t("economy.addToTheQueue")}
        </button>
      </div>
    </form>
  );
}
