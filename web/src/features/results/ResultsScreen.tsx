import type { ReactNode } from "react";
import { Link } from "../../app/Link";
import { ApiError } from "../../net/api";
import { useCatalogue } from "../economy/catalogue";
import { explain, isRefusal, lengthText, lobbyPage } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { useNations } from "../lobby/useNations";
import { PremiumLink } from "../store/PremiumLink";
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
    return <p role="status">Loading the results. Right after the end this can take a moment…</p>;
  }
  return (
    <>
      <PageHeading>The results cannot be shown</PageHeading>
      <p role="alert">{problem(error)}</p>
      <PremiumLink after={error instanceof ApiError ? error.code : ""} />
      {!isRefusal(error, "not_found") && !isRefusal(error, "premium_required") && (
        <button type="button" className="button" onClick={again}>
          Try again
        </button>
      )}
      <p>
        <Link to="/">All matches</Link>
      </p>
    </>
  );
}

function problem(error: unknown): string {
  return isRefusal(error)
    ? explain(error, {
        no_results:
          "This match has no results. It still goes on, or it ended before the game kept any.",
        premium_required:
          "A free account can see the results of a match for 30 days after its end. A premium account can see them for longer.",
        not_found: "Only those who played in a match can see its results.",
      })
    : "The game server cannot be reached.";
}

function Shown({ id, results, names }: { id: string; results: Results; names: Names }) {
  const { ranking, days, winner, duration_days: length } = results;
  const best = ranking.find((place) => place.seat_no === winner);
  const events = timeline(results, names);
  return (
    <>
      <PageHeading>Results of {results.name}</PageHeading>
      <p>
        <strong>
          {best
            ? `${nationOf(best, names)} has won, led by ${best.you ? "you" : playerOf(best)}.`
            : "Nobody has won."}
        </strong>{" "}
        {howItEnded(results)}
      </p>
      <p className="hint">{`${lengthText(length)} · Ended on ${when(results.end_tick, length, names).replace("Day", "day")}`}</p>
      <section aria-labelledby="ranking">
        <h3 id="ranking">Ranking</h3>
        <p className="hint">
          Each score is from 0 to 1,000. A nation that has lost has none, and the one that held out
          longer is ahead.
        </p>
        <Wide label="Ranking">
          <Ranking results={results} names={names} />
        </Wide>
      </section>
      <section aria-labelledby="timeline">
        <h3 id="timeline">What happened</h3>
        {events.length === 0 && (
          <p className="hint">No nation lost, and the Congress adopted nothing.</p>
        )}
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
          <h3 id="days">Total score by day</h3>
          <TotalsChart {...{ days, ranking, winner, names }} />
          <details>
            <summary>Show the scores as a table</summary>
            <Wide label="Total score by day">
              <Totals results={results} names={names} />
            </Wide>
          </details>
        </section>
      )}
      <p>
        <Link to={lobbyPage(id)}>Players</Link>
      </p>
      <p>
        <Link to="/">All matches</Link>
      </p>
    </>
  );
}

/** Holds a table that can be wider than a phone. It takes the focus, so that the arrow keys can move it. */
function Wide({ label, children }: { label: string; children: ReactNode }) {
  return (
    // biome-ignore lint/a11y/noNoninteractiveTabindex: a part that scrolls must be in reach of the keyboard.
    <section className="wide" aria-label={`${label}, table`} tabIndex={0}>
      {children}
    </section>
  );
}

function Ranking({ results, names }: { results: Results; names: Names }) {
  return (
    <table className="ranking">
      <thead>
        <tr>
          <th scope="col">Rank</th>
          <th scope="col" className="words">
            Nation
          </th>
          <th scope="col" className="words">
            Player
          </th>
          <th scope="col">Economy</th>
          <th scope="col">Diplomacy</th>
          <th scope="col">Military</th>
          <th scope="col">Total</th>
          <th scope="col" className="words">
            How it lost
          </th>
        </tr>
      </thead>
      <tbody>
        {results.ranking.map((place) => (
          <tr key={place.seat_no} className={place.you ? "own" : undefined}>
            <td className="words">{place.rank ?? "Not ranked"}</td>
            <th scope="row" className="words">
              {nationOf(place, names)}
              {place.seat_no === results.winner && <span className="hint"> Winner</span>}
            </th>
            <td className="words">
              {playerOf(place)}
              {place.you && " (you)"}
            </td>
            <td>{place.economy}</td>
            <td>{place.diplomacy}</td>
            <td>{place.military}</td>
            <td>
              <strong>{place.total}</strong>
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
          <th scope="col">Day</th>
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
            {ranking.map(({ seat_no }) => (
              <td key={seat_no}>{totals.find((t) => t.seat_no === seat_no)?.total ?? "–"}</td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
