import { t } from "../../i18n";
import type { MarketPrice } from "../../net/gen/imperyalismo/v1/server_pb";
import { formatAmount } from "../economy/amounts";
import { describeHour, HOURS } from "./history";

// In the units of the drawing, which is as wide as a phone.
const WIDTH = 360;
const LEFT = 8;
const STEP = (WIDTH - 2 * LEFT) / HOURS;
/** The price is drawn between these heights, and the volume between the next two. */
const PRICE = { top: 24, bottom: 120 };
const VOLUME = { top: 164, bottom: 212 };
const HEIGHT = 232;

/**
 * Average price and volume by hour, one above the other. An hour without trades is a gap. The table
 * beside it says the same to those who cannot see this.
 */
export function PriceChart({
  history,
  name,
}: {
  history: readonly (Readonly<MarketPrice> | undefined)[];
  name: string;
}) {
  const traded = history.flatMap((price, i) => (price ? [{ ...price, i }] : []));
  const [low, high] = range(traded.map(({ price }) => price));
  const [, most] = range(traded.map(({ quantity }) => quantity));
  // Only places on the screen are worked out with floats.
  const x = (i: number) => LEFT + (i + 0.5) * STEP;
  const y = (price: bigint) =>
    high === low
      ? (PRICE.top + PRICE.bottom) / 2
      : PRICE.bottom - (Number(price - low) / Number(high - low)) * (PRICE.bottom - PRICE.top);
  const line = traded
    .map(({ i, price }) => `${history[i - 1] ? "L" : "M"}${x(i).toFixed(1)} ${y(price).toFixed(1)}`)
    .join("");
  const prices =
    low === high
      ? formatAmount(low)
      : t("market.to", { low: formatAmount(low), high: formatAmount(high) });
  return (
    <svg
      className="chart"
      viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
      role="img"
      aria-label={t("market.chartOfThePriceAndThe", { name, prices })}
    >
      <text x={LEFT} y={12}>
        {t("market.priceDucats", { prices })}
      </text>
      <path className="axis" d={`M${LEFT} ${PRICE.bottom + 12}H${WIDTH - LEFT}`} />
      <path className="price" d={line} />
      {traded.map(({ i, price }) => (
        <circle key={i} className="dot" cx={x(i)} cy={y(price)} r={3} />
      ))}
      <text x={LEFT} y={VOLUME.top - 10}>
        {t("market.tradedAtMostInAnHour", { most: formatAmount(most) })}
      </text>
      <path className="axis" d={`M${LEFT} ${VOLUME.bottom}H${WIDTH - LEFT}`} />
      {traded.map(({ i, quantity }) => {
        const height = Math.max(
          1,
          (Number(quantity) / Number(most)) * (VOLUME.bottom - VOLUME.top),
        );
        return (
          <rect
            key={i}
            className="volume"
            x={x(i) - STEP / 2 + 1}
            y={VOLUME.bottom - height}
            width={STEP - 2}
            height={height}
          />
        );
      })}
      <text x={LEFT} y={HEIGHT - 4}>
        {describeHour(HOURS - 1)}
      </text>
      <text x={WIDTH - LEFT} y={HEIGHT - 4} textAnchor="end">
        {describeHour(0)}
      </text>
      {traded.map(({ i, price, quantity }) => (
        <rect
          key={i}
          className="hour"
          x={x(i) - STEP / 2}
          y={PRICE.top - 6}
          width={STEP}
          height={VOLUME.bottom - PRICE.top + 6}
        >
          <title>
            {t("market.ducatsTraded", {
              hour: describeHour(HOURS - 1 - i),
              price: formatAmount(price),
              quantity: formatAmount(quantity),
            })}
          </title>
        </rect>
      ))}
    </svg>
  );
}

/** The least and the most of amounts, of which there is at least one. */
function range(amounts: readonly bigint[]): [bigint, bigint] {
  const sorted = [...amounts].sort((a, b) => Number(a - b));
  return [sorted[0] as bigint, sorted.at(-1) as bigint];
}
