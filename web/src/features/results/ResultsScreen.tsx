import type { ReactNode } from "react";
import { Link } from "../../app/Link";
import { formatNumber, t } from "../../i18n";
import { ApiError } from "../../net/api";
import { useCatalogue } from "../economy/catalogue";
import { explain, isRefusal, lengthText, lobbyPage } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { useNations } from "../lobby/useNations";
import { PremiumLink } from "../store/PremiumLink";
import { yearText } from "../technology/time";
import {
  dayOf,
  howItEnded,
  howLost,
  type Names,
  nationOf,
  playerOf,
  type Results,
  timeline,
  when,
} from "./results";
import { TotalsChart } from "./TotalsChart";
import { useResults } from "./useResults";

/** How a match ended: the ranking with the exact scores, and what happened in it. */
export function ResultsScreen({ id }: { id: string }) {
  const { results, error, again } = useResults(id);
  const { nationName } = useNations();
  const { catalogue } = useCatalogue(results !== undefined);
  if (results) {
    return <Shown id={id} results={results} names={{ catalogue, nationName }} />;
  }
  if (error === undefined) {
    return <p role="status">{t("results.loadingTheResultsRightAfterThe")}</p>;
  }
  return (
    <>
      <PageHeading>{t("results.theResultsCannotBeShown")}</PageHeading>
      <p role="alert">{problem(error)}</p>
      <PremiumLink after={error instanceof ApiError ? error.code : ""} />
      {!isRefusal(error, "not_found") && !isRefusal(error, "premium_required") && (
        <button type="button" className="button" onClick={again}>
          {t("results.tryAgain")}
        </button>
      )}
      <p>
        <Link to="/">{t("results.allMatches")}</Link>
      </p>
    </>
  );
}

function problem(error: unknown): string {
  return isRefusal(error)
    ? explain(error, {
        no_results: t("results.thisMatchHasNoResultsIt"),
        premium_required: t("results.aFreeAccountCanSeeThe"),
        not_found: t("results.onlyThoseWhoPlayedInA"),
      })
    : t("results.theGameServerCannotBeReached");
}

function Shown({ id, results, names }: { id: string; results: Results; names: Names }) {
  const { ranking, days, winner, duration_days: length } = results;
  const best = ranking.find((place) => place.seat_no === winner);
  const events = timeline(results, names);
  const day = dayOf(results.end_tick);
  const year = names.catalogue.knowledge.year(results.end_tick, length);
  return (
    <>
      <PageHeading>{t("results.resultsOf", { name: results.name })}</PageHeading>
      <p>
        <strong>
          {best
            ? t(best.you ? "results.youHaveWon" : "results.hasWonLedBy", {
                best: nationOf(best, names),
                player: playerOf(best),
              })
            : t("results.nobodyHasWon")}
        </strong>{" "}
        {howItEnded(results)}
      </p>
      <p className="hint">
        {year === undefined
          ? t("results.endedOn", { length: lengthText(length), day })
          : t("results.endedOnIn", { length: lengthText(length), day, year: yearText(year) })}
      </p>
      <section aria-labelledby="ranking">
        <h3 id="ranking">{t("results.ranking")}</h3>
        <p className="hint">{t("results.eachScoreIsFrom0To")}</p>
        <Wide label={t("results.ranking")}>
          <Ranking results={results} names={names} />
        </Wide>
      </section>
      <section aria-labelledby="timeline">
        <h3 id="timeline">{t("results.whatHappened")}</h3>
        {events.length === 0 && <p className="hint">{t("results.noNationLostAndTheCongress")}</p>}
        <ol className="timeline">
          {events.map(({ tick, text }) => (
            <li key={`${tick} ${text}`}>
              <span className="hint">{when(tick, length, names)}</span> {text}
            </li>
          ))}
        </ol>
      </section>
      {days.length > 0 && (
        <section aria-labelledby="days">
          <h3 id="days">{t("results.totalScoreByDay")}</h3>
          <TotalsChart {...{ days, ranking, winner, names }} />
          <details>
            <summary>{t("results.showTheScoresAsATable")}</summary>
            <Wide label={t("results.totalScoreByDay")}>
              <Totals results={results} names={names} />
            </Wide>
          </details>
        </section>
      )}
      <p>
        <Link to={lobbyPage(id)}>{t("results.players")}</Link>
      </p>
      <p>
        <Link to="/">{t("results.allMatches")}</Link>
      </p>
    </>
  );
}

/** Holds a table that can be wider than a phone. It takes the focus, so that the arrow keys can move it. */
function Wide({ label, children }: { label: string; children: ReactNode }) {
  return (
    // biome-ignore lint/a11y/noNoninteractiveTabindex: a part that scrolls must be in reach of the keyboard.
    <section className="wide" aria-label={t("results.tableOf", { name: label })} tabIndex={0}>
      {children}
    </section>
  );
}

function Ranking({ results, names }: { results: Results; names: Names }) {
  return (
    <table className="ranking">
      <thead>
        <tr>
          <th scope="col">{t("results.rank")}</th>
          <th scope="col" className="words">
            {t("results.nation")}
          </th>
          <th scope="col" className="words">
            {t("results.player")}
          </th>
          <th scope="col">{t("results.economy")}</th>
          <th scope="col">{t("results.diplomacy")}</th>
          <th scope="col">{t("results.military")}</th>
          <th scope="col">{t("results.total")}</th>
          <th scope="col" className="words">
            {t("results.howItLost")}
          </th>
        </tr>
      </thead>
      <tbody>
        {results.ranking.map((place) => (
          <tr key={place.seat_no} className={place.you ? "own" : undefined}>
            <td className="words">{place.rank ?? t("results.notRanked")}</td>
            <th scope="row" className="words">
              {nationOf(place, names)}
              {place.seat_no === results.winner && (
                <span className="hint"> {t("results.winner")}</span>
              )}
            </th>
            <td className="words">
              {place.you ? t("results.you", { player: playerOf(place) }) : playerOf(place)}
            </td>
            <td>{formatNumber(place.economy)}</td>
            <td>{formatNumber(place.diplomacy)}</td>
            <td>{formatNumber(place.military)}</td>
            <td>
              <strong>{formatNumber(place.total)}</strong>
            </td>
            <td className="words">{howLost(place, results.duration_days, names) || "–"}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Totals({ results: { days, ranking }, names }: { results: Results; names: Names }) {
  return (
    <table>
      <thead>
        <tr>
          <th scope="col">{t("results.day")}</th>
          {ranking.map((place) => (
            <th key={place.seat_no} scope="col">
              {nationOf(place, names)}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {days.map(({ tick, totals }) => (
          <tr key={tick}>
            <th scope="row">{dayOf(tick)}</th>
            {ranking.map(({ seat_no }) => {
              const own = totals.find((one) => one.seat_no === seat_no);
              return <td key={seat_no}>{own ? formatNumber(own.total) : "–"}</td>;
            })}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
