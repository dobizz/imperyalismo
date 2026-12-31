/** How amounts are written everywhere in the game. The server sends them in thousandths. */

import { formatDecimal, t } from "../../i18n";

/** Writes thousandths exactly, without zeros at the end: 1234500n is "1,234.5". */
export function formatAmount(thousandths: bigint): string {
  const size = thousandths < 0n ? -thousandths : thousandths;
  const fraction = String(size % 1000n).padStart(3, "0");
  return formatDecimal(`${thousandths < 0n ? "-" : ""}${size / 1000n}.${fraction}`);
}

/** The same with a sign for a gain too: "+5", "−5" or "0". */
export function formatChange(thousandths: bigint): string {
  return `${thousandths > 0n ? "+" : ""}${formatAmount(thousandths)}`;
}

/** Money with its unit. */
export function formatMoney(thousandths: bigint): string {
  return t("economy.money2", {
    count: Number(thousandths) / 1000,
    amount: formatAmount(thousandths),
  });
}

/** Money gained or lost, with its sign and unit: "+1 ducat". */
export function formatMoneyChange(thousandths: bigint): string {
  return t("economy.money2", {
    count: Number(thousandths) / 1000,
    amount: formatChange(thousandths),
  });
}

/** A share in thousandths of the whole, as a percentage: 71 is "7.1%". */
export function formatShare(thousandths: number): string {
  return t("economy.percent", { share: formatDecimal(String(thousandths / 10)) });
}
