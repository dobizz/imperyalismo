import type { FormEvent } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { request } from "../../net/api";
import { explain, isRefusal } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { useAction } from "../lobby/useAction";
import { CASES, type CaseSummary, casePage, FIND, moment } from "./moderation";
import { useLoaded } from "./useLoaded";

const REFUSALS = { not_found: "There is no such player, or you cannot open the case." };

/** The accounts about which something waits for a moderator, and a search for others. */
export function CasesScreen() {
  const { data, error, reload } = useLoaded<{ cases: CaseSummary[] }>(CASES);
  return (
    <>
      <PageHeading>Cases</PageHeading>
      <p className="hint">
        Players of a match that you are in, or have left, are not here until it is over, and the
        search does not find them. Once you open a case, you can never join the matches that this
        player is in now. Everything you do here is written down.
      </p>
      <Find />
      {!data && error === undefined && <p role="status">Loading the cases…</p>}
      {error !== undefined && <p role="alert">{problemText(error)}</p>}
      {data && (
        <section aria-labelledby="waiting">
          <h3 id="waiting">Waiting for a decision</h3>
          {data.cases.length === 0 && <p>Nothing is waiting.</p>}
          <ul className="matches">
            {data.cases.map((one) => (
              <li key={one.account}>
                <div>
                  <strong>{one.name ?? "Player without a name"}</strong>
                  <p className="hint">{summary(one)}</p>
                </div>
                <Link
                  to={casePage(one.account)}
                  className="button quiet"
                  label={`Open the case: ${one.name ?? "Player without a name"}`}
                >
                  Open the case
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}
      <button type="button" className="button quiet" onClick={reload}>
        Look again
      </button>
    </>
  );
}

export function problemText(error: unknown): string {
  return isRefusal(error) ? explain(error, REFUSALS) : "The game server cannot be reached.";
}

function summary({ reports, signals, weight, appeals, since }: CaseSummary): string {
  const count = (n: number, word: string) => (n ? [`${n} ${word}${n === 1 ? "" : "s"}`] : []);
  return [
    ...count(appeals, "appeal"),
    ...count(reports, "report"),
    ...(signals ? [`${count(signals, "signal")} of weight ${weight}`] : []),
    `since ${moment(since)}`,
  ].join(" · ");
}

function Find() {
  const { busy, problem, run } = useAction(REFUSALS);
  function find(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = new FormData(event.currentTarget).get("name");
    run(async () => {
      const { account } = await request<{ account: string }>("POST", FIND, { name });
      navigate(casePage(account));
    });
  }
  return (
    <form onSubmit={find}>
      <label htmlFor="player">Name of a player</label>
      <div className="row">
        <input
          id="player"
          name="name"
          autoComplete="off"
          spellCheck={false}
          aria-describedby="find-problem"
        />
        <button type="submit" className="button" disabled={busy}>
          Find
        </button>
      </div>
      <p id="find-problem" role="alert">
        {problem}
      </p>
    </form>
  );
}
