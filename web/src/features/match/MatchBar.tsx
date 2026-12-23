import { Link } from "../../app/Link";
import { type Details, explain, isRefusal, lobbyPage, matchApi } from "../lobby/lobby";
import { useNations } from "../lobby/useNations";
import { usePolled } from "../lobby/usePolled";

const PAUSE = 30_000;

/** Says over the map which match this is and which nation the player has. */
export function MatchBar({ id }: { id: string }) {
  const { data: match, error } = usePolled<Details>(matchApi(id), PAUSE);
  const { nationName } = useNations();
  const nation = match?.seats.find((seat) => seat.you)?.nation;
  return (
    <>
      {match && <strong>{match.name}</strong>}
      {nation && <span>You play {nationName(nation)}</span>}
      {isRefusal(error) && <span role="alert">{explain(error)}</span>}
      {match ? <Link to={lobbyPage(id)}>Players</Link> : <Link to="/">All matches</Link>}
    </>
  );
}
