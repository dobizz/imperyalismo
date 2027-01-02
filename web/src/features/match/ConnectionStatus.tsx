import { useSyncExternalStore } from "react";
import { t } from "../../i18n";
import type { EndReason, MatchStore } from "../../net/matchStore";

const ENDINGS: Record<EndReason, string> = {
  "signed-out": t("match.youAreNoLongerSignedIn"),
  "no-seat": t("match.youHaveNoSeatInThis"),
  over: t("match.theMatchIsOverForYou"),
  "not-running": t("match.thisMatchIsNoLongerRunning"),
  paused: t("match.thisMatchIsPausedReloadThe"),
  suspended: t("match.thisMatchIsSuspendedBecause"),
  refused: t("match.theGameWasOpenedAtAn"),
  "seat-taken": t("match.aBotPlaysYourSeatNow"),
  replaced: t("match.thisMatchWasOpenedSomewhereElse"),
  outdated: t("match.theGameHasBeenUpdatedReload"),
  fault: t("match.theConnectionFailedBecauseOfA"),
};

/** Says whether what is on the screen is live. */
export function ConnectionStatus({ store }: { store: MatchStore }) {
  const connection = useSyncExternalStore(store.subscribe, () => store.getState().connection);
  const tick = useSyncExternalStore(store.subscribe, () => store.getState().view?.tick);
  const text = {
    idle: "",
    connecting: t("match.connecting"),
    live: t("match.live"),
    reconnecting: t("match.connectionLostReconnecting"),
    ended: connection.phase === "ended" ? ENDINGS[connection.reason] : "",
  }[connection.phase];
  return (
    <>
      {/* Only this is read out, when it changes. The tick beside it changes five times a second. */}
      <span role="status">{text}</span>
      {tick !== undefined && (
        <span className="hint">
          {connection.phase === "live"
            ? t("match.tickNumber", { tick: String(tick) })
            : t("match.lastSeenAtTick", { tick: String(tick) })}
        </span>
      )}
      {connection.phase === "ended" && connection.reason === "replaced" && (
        <button type="button" className="button quiet" onClick={() => store.reconnect()}>
          {t("match.playHere")}
        </button>
      )}
    </>
  );
}
