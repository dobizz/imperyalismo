import { type NationBands, ScoreBand, type Season } from "../../net/gen/imperyalismo/v1/score_pb";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import type { PageProps } from "./shared";

const { TRAILING, WEAK, AVERAGE, STRONG, LEADING } = ScoreBand;

const WORDS = new Map([
  [TRAILING, "trailing"],
  [WEAK, "weak"],
  [AVERAGE, "average"],
  [STRONG, "strong"],
  [LEADING, "leading"],
]);

const CATEGORIES: readonly (readonly [string, (bands: NationBands) => ScoreBand, string])[] = [
  ["Economy", ({ economy }) => economy, "money, goods and buildings, income, food and luxuries"],
  [
    "Diplomacy",
    ({ diplomacy }) => diplomacy,
    "reputation, treaties, vassals, annexed nations and minor nations that joined, and votes won in the Congress",
  ],
  ["Military", ({ military }) => military, "army and navy, points in wars, and defended borders"],
];

const wordOf = (band: ScoreBand) => WORDS.get(band) ?? "unknown";

type SeasonProps = Pick<PageProps, "own" | "nationName" | "minute"> & { season: Season };

function SeasonPlaces({ season, own, nationName, minute }: SeasonProps) {
  const title = `Season ${season.number}`;
  const age = Math.max(0, minute - Math.floor(season.tick / TICKS_PER_MINUTE));
  return (
    <>
      <h5>
        {title}, ended {formatMinutes(age)} ago
      </h5>
      <ol className="summary" aria-label={`Places of season ${season.number}`}>
        {season.places.map(({ place, nation }) => (
          <li key={nation}>
            Place {place}: <strong>{nationName(nation)}</strong>
            {nation === own && " (you)"}
          </li>
        ))}
      </ol>
    </>
  );
}

/** How the nations did some hours ago, in words. The server says no more, not even about the player's own nation. */
export function StandingsPage({ scoreboard, own, nationName, minute }: PageProps) {
  return (
    <section aria-label="Standings">
      <h3>Standings</h3>
      {scoreboard ? (
        <>
          <p>
            This is how the nations stood{" "}
            {formatMinutes(Math.max(0, minute - Math.floor(scoreboard.tick / TICKS_PER_MINUTE)))}{" "}
            ago. New standings come every hour.
          </p>
          <ul className="entries" aria-label="Nations by name">
            {scoreboard.nations
              .map((bands) => ({ bands, name: nationName(bands.nation) }))
              .sort((a, b) => a.name.localeCompare(b.name))
              .map(({ bands, name }) => (
                <li key={bands.nation}>
                  <strong>{name}</strong>
                  {bands.nation === own && " (you)"}
                  <dl className="facts">
                    {CATEGORIES.map(([title, bandOf]) => (
                      <div key={title} className="fact-row">
                        <dt>{title}</dt>
                        <dd>{wordOf(bandOf(bands))}</dd>
                      </div>
                    ))}
                  </dl>
                </li>
              ))}
          </ul>
        </>
      ) : (
        <p>There are no standings yet. The first ones come some hours after the start.</p>
      )}
      {scoreboard && scoreboard.seasons.length > 0 && (
        <>
          <h4>Places at the end of each season</h4>
          <p className="hint">
            A match without an end has a ranking for each season. It shows some hours after the
            season is over, and is the same for everybody. It tells who was ahead and not by how
            much: the points stay secret. Nations that have lost since are left out, and the others
            keep their places.
          </p>
          {scoreboard.seasons.toReversed().map((season) => (
            <SeasonPlaces key={season.number} {...{ season, own, nationName, minute }} />
          ))}
        </>
      )}
      <h4>What the words mean</h4>
      <p className="hint">
        Each nation is compared with the best one in each category. From the lowest to the highest:{" "}
        {[...WORDS.values()].join(", ")}. Nobody sees more than this, not even about their own
        nation, and always hours late. Otherwise the standings would tell how large hidden armies
        and treasuries are.
      </p>
      <p className="hint">
        Money, goods and buildings, income, armies and defended borders are compared for each
        province that a nation had at the start. So it counts what became of a nation, and not how
        large it was.
      </p>
      <ul className="summary">
        {CATEGORIES.map(([title, , about]) => (
          <li key={title}>
            {title}: {about}
          </li>
        ))}
      </ul>
    </section>
  );
}
