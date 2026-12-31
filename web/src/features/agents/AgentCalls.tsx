import { type Dispatch, type SetStateAction, useEffect, useId, useState } from "react";
import { t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { request } from "../../net/api";
import { moment } from "../admin/moderation";
import { useAction } from "../lobby/useAction";
import { AGENTS_API, type AgentBudget, type AgentCall, type AgentCalls as Page } from "./agents";
import { becameOf, budgetText, refusedLog } from "./calls";

interface Props {
  match: string;
  /** The names of all agents that the player has allowed here at some time. */
  clients: string[];
}

/** What agents did in a match, for their player alone. Nothing is asked for before it is opened. */
export function AgentCalls(props: Props) {
  const [open, setOpen] = useState(false);
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>{t("agents.whatTheyDid")}</summary>
      {open && <Log {...props} />}
    </details>
  );
}

function Log({ match, clients }: Props) {
  const id = useId();
  const [client, setClient] = useState("");
  const [only, setOnly] = useState("");
  // Counts how often the player wants to see it anew.
  const [round, setRound] = useState(0);
  return (
    <div className="stack">
      <p className="hint">{t("agents.onlyYouSeeThis")}</p>
      <div className="row">
        {clients.length > 1 && (
          <div>
            <label htmlFor={`${id}client`}>{t("agents.ofWhichAgent")}</label>
            <select
              id={`${id}client`}
              value={client}
              onChange={(event) => setClient(event.target.value)}
            >
              <option value="">{t("agents.allAgents")}</option>
              {clients.map((one) => (
                <option key={one} value={one} translate="no">
                  {one}
                </option>
              ))}
            </select>
          </div>
        )}
        <div>
          <label htmlFor={`${id}only`}>{t("agents.show")}</label>
          <select id={`${id}only`} value={only} onChange={(event) => setOnly(event.target.value)}>
            <option value="">{t("agents.showEverything")}</option>
            <option value="orders">{t("agents.showOrders")}</option>
            <option value="refused">{t("agents.showRefused")}</option>
          </select>
        </div>
        <button type="button" className="button quiet" onClick={() => setRound(round + 1)}>
          {t("agents.showAnew")}
        </button>
      </div>
      <Entries
        // A new list for each question, so that an answer to an old one never gets into it.
        key={`${round} ${only} ${client}`}
        path={`${AGENTS_API}/matches/${match}/calls`}
        query={{ agent: client, only }}
      />
    </div>
  );
}

function Entries({ path, query }: { path: string; query: Record<string, string> }) {
  const { busy, problem, run } = useAction(refusedLog);
  const [page, setPage] = useState<Page>();
  const ask = () => run(() => more(path, query, page, setPage));
  // biome-ignore lint/correctness/useExhaustiveDependencies: a list asks by itself only once, and has a new key for another question.
  useEffect(() => {
    ask();
  }, []);
  return (
    <>
      {page && <Budgets budgets={page.budgets} />}
      {page?.calls.length === 0 && <p>{t("agents.nothingInTheLog")}</p>}
      {page && page.calls.length > 0 && (
        <ul>
          {page.calls.map((call) => (
            <Entry key={call.id} call={call} />
          ))}
        </ul>
      )}
      {!page && busy && <p role="status">{t("agents.loadingTheLog")}</p>}
      <p role="alert">{problem}</p>
      {(page ? page.next !== null : problem !== "") && (
        <div className="row">
          <button type="button" className="button quiet" disabled={busy} onClick={ask}>
            {page ? t("agents.showOlder") : t("agents.tryAgain")}
          </button>
        </div>
      )}
    </>
  );
}

/** Asks for the first page, or for the one after those that are there. */
async function more(
  path: string,
  query: Record<string, string>,
  before: Page | undefined,
  setPage: Dispatch<SetStateAction<Page | undefined>>,
) {
  const all = new URLSearchParams({ ...query, before: before?.next ?? "" });
  const page = await request<Page>("GET", `${path}?${all}`);
  setPage({ ...page, calls: [...(before?.calls ?? []), ...page.calls] });
}

function Budgets({ budgets }: { budgets: AgentBudget[] | null }) {
  if (!budgets) {
    return <p>{t("agents.noBudgetsNow")}</p>;
  }
  return (
    <>
      <p>{t("agents.whatIsLeft")}</p>
      <ul>
        {budgets.map((one) => (
          <li key={one.budget}>
            {budgetText(one)}{" "}
            {one.full_in_seconds > 0 && t("agents.allBackIn", { seconds: one.full_in_seconds })}
          </li>
        ))}
      </ul>
    </>
  );
}

function Entry({ call }: { call: AgentCall }) {
  const { first_at, last_at, calls } = call;
  const values = {
    client: <code translate="no">{call.client_id}</code>,
    tool: <code translate="no">{call.tool}</code>,
    time: moment(first_at),
  };
  const details = JSON.stringify(call.arguments);
  return (
    <li>
      {calls === 1 ? (
        <Rich text="agents.used" values={values} />
      ) : (
        <Rich text="agents.usedOften" values={{ ...values, until: moment(last_at), calls }} />
      )}{" "}
      {becameOf(call.outcome)}
      {details !== "{}" && (
        <p className="hint">
          <Rich
            text="agents.withArguments"
            values={{ arguments: <code translate="no">{details}</code> }}
          />
        </p>
      )}
    </li>
  );
}
