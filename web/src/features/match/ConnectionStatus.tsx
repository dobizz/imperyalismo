import { useSyncExternalStore } from "react";
import type { EndReason, MatchStore } from "../../net/matchStore";

const ENDINGS: Record<EndReason, string> = {
  "signed-out": "You are no longer signed in. Reload the page.",
  "no-seat": "You have no seat in this match any more.",
  over: "The match is over for you.",
  "not-running": "This match is no longer running.",
  paused: "This match is paused. Reload the page later to see whether it goes on.",
  refused: "The game was opened at an address that the server does not accept.",
  "seat-taken": "A bot plays your seat now.",
  replaced: "This match was opened somewhere else.",
  outdated: "The game has been updated. Reload the page.",
  fault: "The connection failed because of a fault in the game. Reload the page.",
};

/** Says whether what is on the screen is live. */
export function ConnectionStatus({ store }: { store: MatchStore }) {
  const connection = useSyncExternalStore(store.subscribe, () => store.getState().connection);
  const tick = useSyncExternalStore(store.subscribe, () => store.getState().view?.tick);
  const text = {
    idle: "",
    connecting: "Connecting…",
    live: "Live",
    reconnecting: "Connection lost. Reconnecting…",
    ended: connection.phase === "ended" ? ENDINGS[connection.reason] : "",
  }[connection.phase];
  return (
    <>
      {/* Only this is read out, when it changes. The tick beside it changes five times a second. */}
      <span role="status">{text}</span>
      {tick !== undefined && (
        <span className="hint">{`${connection.phase === "live" ? "Tick" : "Last seen at tick"} ${tick}`}</span>
      )}
      {connection.phase === "ended" && connection.reason === "replaced" && (
        <button type="button" className="button quiet" onClick={() => store.reconnect()}>
          Play here
        </button>
      )}
    </>
  );
}
