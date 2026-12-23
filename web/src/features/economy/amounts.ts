/** How amounts are written everywhere in the game. The server sends them in thousandths. */

const whole = new Intl.NumberFormat("en");

/** Writes thousandths exactly, without zeros at the end: 1234500n is "1,234.5". */
export function formatAmount(thousandths: bigint): string {
  const size = thousandths < 0n ? -thousandths : thousandths;
  const fraction = String(size % 1000n)
    .padStart(3, "0")
    .replace(/0+$/, "");
  return `${thousandths < 0n ? "−" : ""}${whole.format(size / 1000n)}${fraction && `.${fraction}`}`;
}

/** The same with a sign for a gain too: "+5", "−5" or "0". */
export function formatChange(thousandths: bigint): string {
  return `${thousandths > 0n ? "+" : ""}${formatAmount(thousandths)}`;
}

/** Money with its unit. */
export function formatMoney(thousandths: bigint): string {
  return `${formatAmount(thousandths)} ducats`;
}

/** A share in thousandths of the whole, as a percentage: 71 is "7.1%". */
export function formatShare(thousandths: number): string {
  return `${thousandths / 10}%`;
}
