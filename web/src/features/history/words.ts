/** Says in plain words what a historical event does. */

import { formatSigned, inText, t } from "../../i18n";
import type { Names } from "../diplomacy/words";
import { formatAmount, formatMoney } from "../economy/amounts";
import type { EventEffect } from "./catalogue";

export function describeEffect(effect: EventEffect, { catalogue, nationName }: Names): string {
  const { kind, points = 0, percent = 0, count = 0 } = effect;
  const nation = nationName(effect.nation);
  const other = nationName(effect.other ?? "");
  const good = inText(catalogue.good(effect.good ?? ""));
  const amount = BigInt(effect.amount ?? 0);
  switch (kind) {
    case "relation":
      return t("history.theRelationBetweenAndChangesBy", {
        nation,
        other,
        points: formatSigned(points),
      });
    case "lose_good":
      return t("history.losesOfIts", { nation, percent, good });
    case "transfer_good":
      return t("history.givesOrWhatItHasLeft", {
        nation,
        other,
        amount: formatAmount(amount),
        good,
      });
    case "transfer_money":
      return t("history.paysOrWhatItHasLeft", { nation, other, amount: formatMoney(amount) });
    case "units":
      return t("history.joinInIfItHoldsThe", {
        count,
        unit: inText(catalogue.knowledge.unit(effect.unit ?? "")),
        nation,
        province: catalogue.province(effect.province ?? ""),
      });
    default:
      return t("history.somethingThatThisPageDoesNot");
  }
}
