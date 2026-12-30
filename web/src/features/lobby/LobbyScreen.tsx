import type { ReactNode } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { resultsPage } from "../results/results";
import { TutorialEntry } from "../tutorial/TutorialEntry";
import { join, useInvite } from "./invite";
import { JoinForm } from "./JoinForm";
import {
  explain,
  isRefusal,
  isUnderWay,
  lengthText,
  lobbyPage,
  MATCHES,
  mapPage,
  matchPage,
  type Summary,
} from "./lobby";
import { PageHeading } from "./PageHeading";
import { useAction } from "./useAction";
import { usePolled } from "./usePolled";

const PAUSE = 10_000;
const LATE_JOIN = "In progress, you take over a nation of a computer player";

interface Lists {
  open: Summary[];
  mine: Summary[];
  /** The last ones that are over. Missing if the server is older than the client. */
  finished?: Summary[];
}

/** The player's matches, the ones they can join, and the ways to start or find another. */
export function LobbyScreen() {
  const { data, error, update } = usePolled<Lists>(MATCHES, PAUSE);
  const { busy, problem, run } = useAction();
  const invite = useInvite();

  const enter = (id: string) =>
    run(async () => {
      navigate(matchPage(await join(id)));
    });

  // It is no match like the others, and has a place of its own.
  const tutorial = data?.mine.find((match) => match.tutorial);
  const mine = data?.mine.filter((match) => !match.tutorial) ?? [];

  return (
    <>
      <PageHeading>Matches</PageHeading>
      {invite && (
        <p className="notice">
          You opened an invitation. <Link to={lobbyPage(invite.id)}>Go to that match</Link>
        </p>
      )}
      {data && (
        <TutorialEntry
          running={tutorial?.id}
          isNew={mine.length === 0 && !data.finished?.length}
          onEnd={() => update({ ...data, mine })}
        />
      )}
      <p>
        <Link to="/lobby/new" className="button">
          Create a match
        </Link>
      </p>
      {!data && !error && <p role="status">Loading the matches…</p>}
      {error !== undefined && (
        <p role="alert">
          {isRefusal(error) ? explain(error) : "The game server cannot be reached. Trying again."}
        </p>
      )}
      <p role="alert">{problem}</p>
      {data && (
        <>
          <section aria-labelledby="mine">
            <h3 id="mine">Your matches</h3>
            {mine.length === 0 && <p className="hint">You are not in a match.</p>}
            <ul className="matches">
              {mine.map((match) => (
                <MatchItem key={match.id} match={match} title={<strong>{match.name}</strong>}>
                  <OpenLink match={match} />
                </MatchItem>
              ))}
            </ul>
          </section>
          {data.finished && data.finished.length > 0 && (
            <section aria-labelledby="finished">
              <h3 id="finished">Finished matches</h3>
              <ul className="matches">
                {data.finished.map((match) => (
                  <MatchItem key={match.id} match={match} title={<strong>{match.name}</strong>}>
                    <Link
                      to={resultsPage(match.id)}
                      className="button quiet"
                      label={`Results: ${match.name}`}
                    >
                      Results
                    </Link>
                  </MatchItem>
                ))}
              </ul>
            </section>
          )}
          <section aria-labelledby="open">
            <h3 id="open">Open matches</h3>
            {data.open.length === 0 && (
              <p className="hint">There is no open match now. Create one and invite others.</p>
            )}
            <ul className="matches">
              {data.open.map((match) => (
                <MatchItem
                  key={match.id}
                  match={match}
                  title={<Link to={lobbyPage(match.id)}>{match.name}</Link>}
                  canJoin
                >
                  <button
                    type="button"
                    className="button quiet"
                    aria-label={`Join ${match.name}`}
                    disabled={busy}
                    onClick={() => enter(match.id)}
                  >
                    Join
                  </button>
                </MatchItem>
              ))}
            </ul>
          </section>
        </>
      )}
      <section aria-labelledby="invited">
        <h3 id="invited">Join a private match</h3>
        <JoinForm />
      </section>
    </>
  );
}

function OpenLink({ match }: { match: Summary }) {
  const [to, text] = isUnderWay(match.status)
    ? [mapPage(match.id), "Open the map"]
    : [lobbyPage(match.id), "Open"];
  return (
    <Link to={to} className="button quiet" label={`${text}: ${match.name}`}>
      {text}
    </Link>
  );
}

function MatchItem(props: {
  match: Summary;
  title: ReactNode;
  children: ReactNode;
  /** The player is not in it yet. */
  canJoin?: boolean;
}) {
  const { match, title, children, canJoin } = props;
  return (
    <li>
      <div>
        {title}
        <p className="hint">{summary(match, canJoin ?? false)}</p>
      </div>
      {children}
    </li>
  );
}

/** One line about a match. */
function summary(match: Summary, canJoin: boolean): string {
  const bots = `${match.bots} ${match.bots === 1 ? "bot" : "bots"}`;
  return [
    match.is_host ? "You host" : `Host: ${match.host ?? "none"}`,
    lengthText(match.duration_days),
    `${match.seats_taken} of ${match.max_seats} seats taken${match.bots ? `, ${bots}` : ""}`,
    match.private && "Private",
    isUnderWay(match.status) && (canJoin ? LATE_JOIN : "Started"),
  ]
    .filter(Boolean)
    .join(" · ");
}
