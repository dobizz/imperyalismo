import type { ReactNode } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { formatFacts, t } from "../../i18n";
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
const LATE_JOIN = t("lobby.inProgressYouTakeOverA");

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
      <PageHeading>{t("lobby.matches")}</PageHeading>
      {invite && (
        <p className="notice">
          {t("lobby.youOpenedAnInvitation")}{" "}
          <Link to={lobbyPage(invite.id)}>{t("lobby.goToThatMatch")}</Link>
        </p>
      )}
      {data && (
        <TutorialEntry
          running={tutorial?.id}
          suspended={tutorial?.suspended}
          isNew={mine.length === 0 && !data.finished?.length}
          onEnd={() => update({ ...data, mine })}
        />
      )}
      <p>
        <Link to="/lobby/new" className="button">
          {t("lobby.createAMatch")}
        </Link>
      </p>
      {!data && !error && <p role="status">{t("lobby.loadingTheMatches")}</p>}
      {error !== undefined && (
        <p role="alert">
          {isRefusal(error) ? explain(error) : t("lobby.theGameServerCannotBeReached")}
        </p>
      )}
      <p role="alert">{problem}</p>
      {data && (
        <>
          <section aria-labelledby="mine">
            <h3 id="mine">{t("lobby.yourMatches")}</h3>
            {mine.length === 0 && <p className="hint">{t("lobby.youAreNotInAMatch")}</p>}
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
              <h3 id="finished">{t("lobby.finishedMatches")}</h3>
              <ul className="matches">
                {data.finished.map((match) => (
                  <MatchItem key={match.id} match={match} title={<strong>{match.name}</strong>}>
                    <Link
                      to={resultsPage(match.id)}
                      className="button quiet"
                      label={t("lobby.results", { name: match.name })}
                    >
                      {t("lobby.results2")}
                    </Link>
                  </MatchItem>
                ))}
              </ul>
            </section>
          )}
          <section aria-labelledby="open">
            <h3 id="open">{t("lobby.openMatches")}</h3>
            {data.open.length === 0 && <p className="hint">{t("lobby.thereIsNoOpenMatchNow")}</p>}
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
                    aria-label={t("lobby.join", { name: match.name })}
                    disabled={busy}
                    onClick={() => enter(match.id)}
                  >
                    {t("lobby.join2")}
                  </button>
                </MatchItem>
              ))}
            </ul>
          </section>
        </>
      )}
      <section aria-labelledby="invited">
        <h3 id="invited">{t("lobby.joinAPrivateMatch")}</h3>
        <JoinForm />
      </section>
    </>
  );
}

function OpenLink({ match }: { match: Summary }) {
  const [to, text] = isUnderWay(match.status)
    ? [mapPage(match.id), t("lobby.openTheMap")]
    : [lobbyPage(match.id), t("lobby.open")];
  return (
    <Link
      to={to}
      className="button quiet"
      label={t(isUnderWay(match.status) ? "lobby.openTheMapOf" : "lobby.openMatch", {
        name: match.name,
      })}
    >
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
        {match.suspended && <p>{t("lobby.thisMatchIsSuspendedBecause")}</p>}
      </div>
      {children}
    </li>
  );
}

/** One line about a match. */
function summary(match: Summary, canJoin: boolean): string {
  return formatFacts([
    match.is_host
      ? t("lobby.youHost")
      : match.host
        ? t("lobby.host", { host: match.host })
        : t("lobby.noHost"),
    lengthText(match.duration_days),
    t(match.bots ? "lobby.ofSeatsTakenWithBots" : "lobby.ofSeatsTaken", {
      taken: match.seats_taken,
      seats: match.max_seats,
      bots: match.bots,
    }),
    match.private && t("lobby.private"),
    isUnderWay(match.status) &&
      (match.suspended ? t("lobby.suspended") : canJoin ? LATE_JOIN : t("lobby.started")),
  ]);
}
