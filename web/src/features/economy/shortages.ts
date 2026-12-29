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
        add(lacking, `${catalogue.building(building)} in ${place}`);
      }
    }
    const orders: [string, { wait: WaitReason; missing: Stock[] } | undefined][] = [
      ...province.queue.map((order): [string, typeof order] => [
        `building ${catalogue.building(order.building)} in ${place}`,
        order,
      ]),
      ...province.recruitment.map((order): [string, typeof order] => [
        `training ${catalogue.knowledge.unit(order.unit)} in ${place}`,
        order,
      ]),
      [`training artisans in ${place}`, province.artisanTraining],
      [`training masters in ${place}`, province.masterTraining],
      [`surveying ${place}`, province.survey],
      [`moving the capital to ${place}`, province.capitalMove],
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
