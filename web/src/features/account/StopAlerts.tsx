import { useState } from "react";
import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { ApiError, request } from "../../net/api";

/** Where the link in every email leads. The secret of the player is behind the "#". */
export const STOP_PAGE = "/alerts/stop";

/** Turns off the emails without signing in. It needs a click, because mail programs open links to check them. */
export function StopAlerts() {
  const [state, setState] = useState<"asking" | "stopping" | "stopped">("asking");
  const [problem, setProblem] = useState("");

  async function stop() {
    setState("stopping");
    setProblem("");
    try {
      await request("POST", "/api/alerts/stop", { token: window.location.hash.slice(1) });
      setState("stopped");
    } catch (error) {
      const unknown = error instanceof ApiError && error.code === "not_found";
      setProblem(
        unknown ? t("account.thisLinkIsNotCompleteOr") : t("account.thatDidNotWorkPleaseTry"),
      );
      setState("asking");
    }
  }

  return (
    <main className="shell">
      <h1>{t("app.imperyalismo")}</h1>
      <h2>{t("account.stopAlertsByEmail")}</h2>
      {state === "stopped" ? (
        <p role="status">{t("account.youGetNoMoreAlertsBy")}</p>
      ) : (
        <>
          <p>{t("account.theGameThenSendsYouNo")}</p>
          <button type="button" className="button" disabled={state === "stopping"} onClick={stop}>
            {t("account.stopAllEmails")}
          </button>
          <p role="alert">{problem}</p>
        </>
      )}
      <Link to="/">{t("account.goToTheGame")}</Link>
    </main>
  );
}
