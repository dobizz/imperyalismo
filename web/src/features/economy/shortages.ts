import { t } from "../../i18n";
import { type Stock, WaitReason } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Economy } from "../../net/view";
import type { Catalogue } from "./catalogue";
import { isHeldUp, isStuck } from "./words";

/** What the server says is waiting for each good, or for money under the empty key. */
export function shortages(economy: Economy, catalogue: Catalogue): Map<string, string[]> {
  const waiting = new Map<string, string[]>();
  const add = (good: string, what: string) =>
    waiting.set(good, [...(waiting.get(good) ?? []), what]);
  for (const province of economy.provinces.values()) {
    const place = catalogue.province(province.province);
    for (const { building, lacking } of province.buildings) {
      if (lacking) {
        add(lacking, t("economy.in", { building: catalogue.building(building), place }));
      }
    }
    const orders: [string, { wait: WaitReason; missing: Stock[] } | undefined][] = [
      ...province.queue.map((order): [string, typeof order] => [
        t("economy.buildingIn", { building: catalogue.building(order.building), place }),
        order,
      ]),
      ...province.recruitment.map((order): [string, typeof order] => [
        t("economy.trainingIn", { unit: catalogue.knowledge.unit(order.unit), place }),
        order,
      ]),
      [t("economy.trainingArtisansIn", { place }), province.artisanTraining],
      [t("economy.trainingMastersIn", { place }), province.masterTraining],
      [t("economy.surveying", { place }), province.survey],
      [t("economy.movingTheCapitalTo", { place }), province.capitalMove],
    ];
    for (const [what, order] of orders) {
      if (order?.wait === WaitReason.RESOURCES) {
        for (const { good } of order.missing) {
          add(good, what);
        }
      }
    }
  }
  return waiting;
}

/** How many things in a province the server says are held up. */
export function countBlocked(
  province: NonNullable<ReturnType<Economy["provinces"]["get"]>>,
): number {
  const { buildings, queue, recruitment, artisanTraining, masterTraining, survey, capitalMove } =
    province;
  const orders = [...queue, ...recruitment, artisanTraining, masterTraining, survey, capitalMove];
  return (
    buildings.filter(isHeldUp).length +
    orders.filter((order) => order !== undefined && isStuck(order.wait)).length
  );
}
