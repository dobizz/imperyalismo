/** Says in plain words what a historical event does. */
import type { Names } from "../diplomacy/words";
import { formatAmount, formatMoney } from "../economy/amounts";
import type { EventEffect } from "./catalogue";

export function describeEffect(effect: EventEffect, { catalogue, nationName }: Names): string {
  const { kind, points = 0, percent = 0, count = 0 } = effect;
  const nation = nationName(effect.nation);
  const other = nationName(effect.other ?? "");
  const good = catalogue.good(effect.good ?? "").toLowerCase();
  const amount = BigInt(effect.amount ?? 0);
  switch (kind) {
    case "relation":
      return `The relation between ${nation} and ${other} changes by ${points > 0 ? "+" : "−"}${Math.abs(points)}.`;
    case "lose_good":
      return `${nation} loses ${percent}% of its ${good}.`;
    case "transfer_good":
      return `${nation} gives ${other} ${formatAmount(amount)} ${good}, or what it has left.`;
    case "transfer_money":
      return `${nation} pays ${other} ${formatMoney(amount)}, or what it has left.`;
    case "units":
      return `${count} ${catalogue.knowledge.unit(effect.unit ?? "").toLowerCase()} join ${nation} in ${catalogue.province(effect.province ?? "")}, if it holds the town.`;
    default:
      return "Something that this page does not know. Reload the page to see it.";
  }
}
