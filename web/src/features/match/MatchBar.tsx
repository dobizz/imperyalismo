import { Link } from "../../app/Link";
import type { MatchStore } from "../../net/matchStore";
import { explain, isRefusal, lobbyPage } from "../lobby/lobby";
import { ConnectionStatus } from "./ConnectionStatus";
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
  const nation = match?.seats.find((seat) => seat.you)?.nation;
  return (
    <>
      {match && <strong>{match.name}</strong>}
      {nation && <span>You play {nationName(nation)}</span>}
      {started && <ConnectionStatus store={store} />}
      {isRefusal(error) && <span role="alert">{explain(error)}</span>}
      {match ? <Link to={lobbyPage(id)}>Players</Link> : <Link to="/">All matches</Link>}
    </>
  );
}
