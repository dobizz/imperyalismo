import { Link } from "../../app/Link";
import { t } from "../../i18n";
import type { Elimination } from "../lobby/lobby";
import { lobbyPage } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { resultsPage } from "../results/results";
import type { Outcome } from "./outcome";

const TITLES: Readonly<Record<Outcome["kind"], string>> = {
  won: t("match.youHaveWon"),
  lost: t("match.youHaveLost"),
  over: t("match.theMatchIsOver"),
  unknown: t("match.theMatchIsOverForYou2"),
};

const REASONS: Readonly<Record<Elimination, string>> = {
  military: t("match.yourNationLostItsLastProvince"),
  economic: t("match.yourNationWentBankruptSellingAll"),
  diplomatic: t("match.yourNationAgreedToBecomeA"),
  resigned: t("match.youResigned"),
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
      <PageHeading Level="h1">{TITLES[kind]}</PageHeading>
      {finished && timeUp && <p>{t("match.theTimeOfTheMatchWas")}</p>}
      {kind === "won" && (
        <p>
          {timeUp ? t("match.yourNationHasTheHighestScore") : t("match.yourNationIsTheLastOne")}
        </p>
      )}
      {kind === "lost" && route && <p>{REASONS[route]}</p>}
      {kind === "lost" && lives && <p>{t("match.ifYourNationHadLandLeft")}</p>}
      {kind !== "won" && winner && <p>{t("match.hasWon", { winner: nationName(winner) })}</p>}
      {kind !== "won" && finished && !winner && <p>{t("match.nobodyHasWon")}</p>}
      {kind === "lost" && (
        <p>
          {finished ? t("match.theMatchIsOver2") : t("match.theMatchGoesOnWithoutYou")}{" "}
          {t("match.youCannotJoinItAgain")}
        </p>
      )}
      {finished && (
        <p>
          <Link to={resultsPage(id)}>{t("match.results")}</Link>
        </p>
      )}
      <p>
        <Link to={lobbyPage(id)}>{t("match.players")}</Link>
      </p>
      <p>
        <Link to="/">{t("match.allMatches")}</Link>
      </p>
    </main>
  );
}
