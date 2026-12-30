import { compareTexts, formatFacts, t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { type NationBands, ScoreBand, type Season } from "../../net/gen/imperyalismo/v1/score_pb";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import type { PageProps } from "./shared";

const { TRAILING, WEAK, AVERAGE, STRONG, LEADING } = ScoreBand;

const WORDS = new Map([
  [TRAILING, t("diplomacy.trailing")],
  [WEAK, t("diplomacy.weak")],
  [AVERAGE, t("diplomacy.average")],
  [STRONG, t("diplomacy.strong")],
  [LEADING, t("diplomacy.leading")],
]);

const CATEGORIES: readonly (readonly [string, (bands: NationBands) => ScoreBand, string])[] = [
  [
    t("diplomacy.economy"),
    ({ economy }) => economy,
    t("diplomacy.moneyGoodsAndBuildingsIncomeFood"),
  ],
  [
    t("diplomacy.diplomacy"),
    ({ diplomacy }) => diplomacy,
    t("diplomacy.reputationTreatiesVassalsAnnexedNationsAnd"),
  ],
  [t("diplomacy.military"), ({ military }) => military, t("diplomacy.armyAndNavyPointsInWars")],
];

const wordOf = (band: ScoreBand) => WORDS.get(band) ?? t("diplomacy.unknown");

type SeasonProps = Pick<PageProps, "own" | "nationName" | "minute"> & { season: Season };

function SeasonPlaces({ season, own, nationName, minute }: SeasonProps) {
  const title = t("diplomacy.season", { number: season.number });
  const age = Math.max(0, minute - Math.floor(season.tick / TICKS_PER_MINUTE));
  return (
    <>
      <h5>{t("diplomacy.endedAgo", { title, age: formatMinutes(age) })}</h5>
      <ol className="summary" aria-label={t("diplomacy.placesOfSeason", { number: season.number })}>
        {season.places.map(({ place, nation }) => (
          <li key={nation}>
            <Rich
              text={nation === own ? "diplomacy.placeOfYou" : "diplomacy.place"}
              values={{ place, name: <strong>{nationName(nation)}</strong> }}
            />
          </li>
        ))}
      </ol>
    </>
  );
}

/** How the nations did some hours ago, in words. The server says no more, not even about the player's own nation. */
export function StandingsPage({ scoreboard, own, nationName, minute }: PageProps) {
  return (
    <section aria-label={t("diplomacy.standings")}>
      <h3>{t("diplomacy.standings")}</h3>
      {scoreboard ? (
        <>
          <p>
            {t("diplomacy.thisIsHowTheNationsStood", {
              age: formatMinutes(
                Math.max(0, minute - Math.floor(scoreboard.tick / TICKS_PER_MINUTE)),
              ),
            })}
          </p>
          <ul className="entries" aria-label={t("diplomacy.nationsByName")}>
            {scoreboard.nations
              .map((bands) => ({ bands, name: nationName(bands.nation) }))
              .sort((a, b) => compareTexts(a.name, b.name))
              .map(({ bands, name }) => (
                <li key={bands.nation}>
                  <Rich
                    text={bands.nation === own ? "diplomacy.nameOfYou" : "diplomacy.name"}
                    values={{ name: <strong>{name}</strong> }}
                  />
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
        <p>{t("diplomacy.thereAreNoStandingsYetThe")}</p>
      )}
      {scoreboard && scoreboard.seasons.length > 0 && (
        <>
          <h4>{t("diplomacy.placesAtTheEndOfEach")}</h4>
          <p className="hint">{t("diplomacy.aMatchWithoutAnEndHas")}</p>
          {scoreboard.seasons.toReversed().map((season) => (
            <SeasonPlaces key={season.number} {...{ season, own, nationName, minute }} />
          ))}
        </>
      )}
      <h4>{t("diplomacy.whatTheWordsMean")}</h4>
      <p className="hint">
        {t("diplomacy.eachNationIsComparedWithThe", {
          words: formatFacts([...WORDS.values()], ", "),
        })}
      </p>
      <p className="hint">{t("diplomacy.moneyGoodsAndBuildingsIncomeArmies")}</p>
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
