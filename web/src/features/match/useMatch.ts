import { useEffect, useState, useSyncExternalStore } from "react";
import { navigate } from "../../app/usePath";
import type { MatchMap } from "../../game/matchMap";
import type { MatchStore } from "../../net/matchStore";
import { type Details, lobbyPage, matchApi } from "../lobby/lobby";
import { usePolled } from "../lobby/usePolled";
import { type Outcome, outcomeOf } from "./outcome";

const PAUSE = 30_000;
/** While the server builds the map or writes down how the match ended, which takes a moment. */
const SHORT_PAUSE = 1_000;

export interface Match {
  readonly match: Details | undefined;
  readonly error: unknown;
  /** The match has run, so the store is open. */
  readonly started: boolean;
  /** How the match ended for the player, or undefined while it goes on. */
  readonly outcome: Outcome | undefined;
}

/** Follows a match, and keeps the store open for as long as the player has a part in it. */
export function useMatch(id: string, store: MatchStore, map: MatchMap): Match {
  const [pause, setPause] = useState(PAUSE);
  const { data: match, error } = usePolled<Details>(matchApi(id), pause);
  const over = useSyncExternalStore(store.subscribe, () => store.getState().over);
  const ended = useSyncExternalStore(store.subscribe, () => {
    const { connection } = store.getState();
    return connection.phase === "ended" && connection.reason === "over";
  });
  const outcome = outcomeOf(match, over, ended);
  const soon = match?.status === "starting" || outcome?.kind === "unknown";
  useEffect(() => setPause(soon ? SHORT_PAUSE : PAUSE), [soon]);
  // Once the match has run, the socket says what happens to it, so it stays open.
  const [started, setStarted] = useState(false);
  // Who can still join it sees that it runs, but has no map of it.
  const outside = match?.late_join && !match.seats.some((seat) => seat.you);
  if (match?.status === "running" && !outside && !outcome && !started) {
    setStarted(true);
  }
  useEffect(() => {
    if (outside) {
      navigate(lobbyPage(id));
    }
  }, [outside, id]);
  // Before the effect that opens the store, because the first view needs the colours of the seats.
  const seats = match?.seats;
  useEffect(() => map.setSeats(seats ?? []), [map, seats]);
  useEffect(() => {
    if (started) {
      store.open();
      return () => store.close();
    }
  }, [store, started]);
  return { match, error, started, outcome };
}
