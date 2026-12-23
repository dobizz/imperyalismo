import { useEffect, useState } from "react";
import { Link } from "../../app/Link";
import type { MatchMap } from "../../game/matchMap";
import type { MatchStore } from "../../net/matchStore";
import { type Details, explain, isRefusal, lobbyPage, matchApi } from "../lobby/lobby";
import { useNations } from "../lobby/useNations";
import { usePolled } from "../lobby/usePolled";
import { ConnectionStatus } from "./ConnectionStatus";

const PAUSE = 30_000;
/** While the server builds the map, which takes a moment. */
const STARTING_PAUSE = 1_000;

/** Says over the map which match this is and which nation the player has. */
export function MatchBar({ id, store, map }: { id: string; store: MatchStore; map: MatchMap }) {
  const [pause, setPause] = useState(PAUSE);
  const { data: match, error } = usePolled<Details>(matchApi(id), pause);
  const { nationName } = useNations();
  const nation = match?.seats.find((seat) => seat.you)?.nation;
  useEffect(() => setPause(match?.status === "starting" ? STARTING_PAUSE : PAUSE), [match?.status]);
  // Once the match has run, the socket says what happens to it, so it stays open.
  const [started, setStarted] = useState(false);
  if (match?.status === "running" && !started) {
    setStarted(true);
  }
  // Before the effect that opens the store, because the first view needs the colours of the seats.
  const seats = match?.seats;
  useEffect(() => map.setSeats(seats ?? []), [map, seats]);
  useEffect(() => {
    if (started) {
      store.open();
      return () => store.close();
    }
  }, [store, started]);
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
