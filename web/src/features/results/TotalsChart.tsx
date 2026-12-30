import { formatFacts, t } from "../../i18n";
import { type Day, dayOf, type Names, nationOf, type Place } from "./results";

// In the units of the drawing, which is as wide as a phone.
const WIDTH = 360;
const LEFT = 8;
const TOP = 24;
const BOTTOM = 172;
const HEIGHT = 192;

/**
 * The total score of every nation by day. The nation of the player and the winner stand out, and the others are thin. The
 * table below it says the same to those who cannot see this.
 */
export function TotalsChart({
  days,
  ranking,
  winner,
  names,
}: {
  days: readonly Day[];
  ranking: readonly Place[];
  winner: number | null;
  names: Names;
}) {
  const most = Math.max(1, ...days.flatMap((day) => day.totals.map(({ total }) => total)));
  const first = days[0]?.tick ?? 0;
  const last = days.at(-1)?.tick ?? 0;
  const x = (tick: number) =>
    last === first ? WIDTH / 2 : LEFT + ((tick - first) / (last - first)) * (WIDTH - 2 * LEFT);
  const y = (total: number) => BOTTOM - (total / most) * (BOTTOM - TOP);
  const styleOf = (place: Place) => {
    if (place.you) {
      return "own";
    }
    return place.seat_no === winner ? "winner" : "other";
  };
  // Those that stand out are drawn last, so they lie on top.
  const order = ["other", "winner", "own"];
  const lines = ranking
    .map((place) => ({
      place,
      style: styleOf(place),
      points: days.flatMap(({ tick, totals }) => {
        const own = totals.find(({ seat_no }) => seat_no === place.seat_no);
        return own ? [{ x: x(tick), y: y(own.total) }] : [];
      }),
    }))
    .sort((a, b) => order.indexOf(a.style) - order.indexOf(b.style));
  const of = (style: string) => lines.find((line) => line.style === style)?.place;
  const [own, best] = [of("own"), of("winner")];
  return (
    <figure className="totals">
      <svg
        className="chart"
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        role="img"
        aria-label={t("results.chartOfTheTotalScoreOf", { most })}
      >
        <text x={LEFT} y={12}>
          {t("results.totalScoreAtMost", { most })}
        </text>
        <path className="axis" d={`M${LEFT} ${BOTTOM}H${WIDTH - LEFT}`} />
        {lines.map(({ place, style, points }) => (
          <g key={place.seat_no} className={style}>
            <title>{nationOf(place, names)}</title>
            <path
              className="total"
              d={points
                .map((p, i) => `${i ? "L" : "M"}${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
                .join("")}
            />
            {/* A line of one day would not be seen. */}
            {points.length === 1 &&
              points.map((p) => <circle key="only" className="end" cx={p.x} cy={p.y} r={3} />)}
          </g>
        ))}
        <text x={LEFT} y={HEIGHT - 4}>
          {t("results.day2", { day: dayOf(first) })}
        </text>
        {last !== first && (
          <text x={WIDTH - LEFT} y={HEIGHT - 4} textAnchor="end">
            {t("results.day2", { day: dayOf(last) })}
          </text>
        )}
      </svg>
      <figcaption className="hint">
        {formatFacts(
          [
            own && t("results.thickLineYourNation", { own: nationOf(own, names) }),
            best && t("results.dashedLineTheWinner", { best: nationOf(best, names) }),
            t("results.thinLinesTheOtherNations"),
          ],
          " ",
        )}
      </figcaption>
    </figure>
  );
}
