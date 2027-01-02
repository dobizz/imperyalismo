import { useRef } from "react";
import { Link } from "../../app/Link";
import { useTitle } from "../../app/useTitle";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { AgentAsks } from "../agents/AgentAsks";
import { INDEX } from "../encyclopedia/names";
import { useOpenPage } from "../encyclopedia/openPage";
import { TITLE } from "../encyclopedia/words";
import { explain, isRefusal, lobbyPage } from "../lobby/lobby";
import { ConnectionStatus } from "./ConnectionStatus";
import { SeatLetter } from "./SeatLetter";
import type { Match } from "./useMatch";

/** Says over the map which match this is and which nation the player has. */
export function MatchBar({
  id,
  store,
  state: { match, error, started },
  nationName,
}: {
  id: string;
  store: MatchStore;
  state: Match;
  nationName: (key: string) => string;
}) {
  const openPage = useOpenPage();
  const heading = useRef<HTMLHeadingElement>(null);
  useTitle(heading);
  const own = match?.seats.find((seat) => seat.you);
  const nation = own?.nation;
  return (
    <>
      {match && <h1 ref={heading}>{match.name}</h1>}
      {nation && (
        <span>
          <SeatLetter nation={nation} />
          <span>{t("match.youPlay", { nation: nationName(nation) })}</span>
        </span>
      )}
      {match?.suspended && !started && (
        <span role="status">{t("match.thisMatchIsSuspendedBecause")}</span>
      )}
      {started && <ConnectionStatus store={store} />}
      {own?.agent && <AgentAsks match={id} />}
      {isRefusal(error) && <span role="alert">{explain(error)}</span>}
      <Link to={INDEX} open={openPage}>
        {TITLE}
      </Link>
      {match ? (
        <Link to={lobbyPage(id)}>{t("match.players")}</Link>
      ) : (
        <Link to="/">{t("match.allMatches")}</Link>
      )}
    </>
  );
}
