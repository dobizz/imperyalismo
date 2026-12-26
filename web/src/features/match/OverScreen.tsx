import { Link } from "../../app/Link";
import type { Elimination } from "../lobby/lobby";
import { lobbyPage } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { resultsPage } from "../results/results";
import type { Outcome } from "./outcome";

const TITLES: Readonly<Record<Outcome["kind"], string>> = {
  won: "You have won",
  lost: "You have lost",
  over: "The match is over",
  unknown: "The match is over for you",
};

const REASONS: Readonly<Record<Elimination, string>> = {
  military: "Your nation lost its last province.",
  economic:
    "Your nation went bankrupt. Selling all its goods did not bring enough to pay its debt.",
  diplomatic: "Your nation agreed to become a part of its overlord.",
  resigned: "You resigned.",
};

/** All that a player sees of a match that is over for them: how it ended, and nothing of the world. */
export function OverScreen({
  id,
  name,
  outcome: { kind, route, finished, winner, timeUp },
  nationName,
}: {
  id: string;
  /** The name of the match, once it is known. */
  name: string | undefined;
  outcome: Outcome;
  nationName: (key: string) => string;
}) {
  const lives = route === "economic" || route === "resigned";
  return (
    <main className="shell">
      {name && <p>{name}</p>}
      <PageHeading>{TITLES[kind]}</PageHeading>
      {finished && timeUp && <p>The time of the match was up, so the scores decided.</p>}
      {kind === "won" && (
        <p>
          {timeUp ? "Your nation has the highest score." : "Your nation is the last one standing."}
        </p>
      )}
      {kind === "lost" && route && <p>{REASONS[route]}</p>}
      {kind === "lost" && lives && (
        <p>If your nation had land left, it goes on as a minor nation, which no player leads.</p>
      )}
      {kind !== "won" && winner && <p>{nationName(winner)} has won.</p>}
      {kind !== "won" && finished && !winner && <p>Nobody has won.</p>}
      {kind === "lost" && (
        <p>
          {finished ? "The match is over." : "The match goes on without you."} You cannot join it
          again.
        </p>
      )}
      {finished && (
        <p>
          <Link to={resultsPage(id)}>Results</Link>
        </p>
      )}
      <p>
        <Link to={lobbyPage(id)}>Players</Link>
      </p>
      <p>
        <Link to="/">All matches</Link>
      </p>
    </main>
  );
}
