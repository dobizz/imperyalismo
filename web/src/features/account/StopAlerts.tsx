import { useState } from "react";
import { Link } from "../../app/Link";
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
        unknown
          ? "This link is not complete, or the account is gone."
          : "That did not work. Please try again.",
      );
      setState("asking");
    }
  }

  return (
    <main className="shell">
      <h1>Imperyalismo</h1>
      <h2>Stop alerts by email</h2>
      {state === "stopped" ? (
        <p role="status">
          You get no more alerts by email. You can choose them again in your account.
        </p>
      ) : (
        <>
          <p>The game then sends you no more alerts by email. Nothing else changes.</p>
          <button type="button" className="button" disabled={state === "stopping"} onClick={stop}>
            Stop all emails
          </button>
          <p role="alert">{problem}</p>
        </>
      )}
      <Link to="/">Go to the game</Link>
    </main>
  );
}
