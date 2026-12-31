import { type FormEvent, useId, useState } from "react";
import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { request } from "../../net/api";
import { moment } from "../admin/moderation";
import { useAction } from "../lobby/useAction";
import { STORE } from "../store/store";
import { AgentCalls } from "./AgentCalls";
import { AgentRequests } from "./AgentRequests";
import {
  AGENTS_API,
  type Agent,
  type AgentEvent,
  type AgentMatch,
  type Agents,
  READ,
  refusals,
  SCOPES,
  scopeText,
} from "./agents";

interface Props {
  match: AgentMatch;
  agents: Agents;
  /** Takes the answer to a change, which is all that the page shows. */
  onChange: (agents: Agents) => void;
}

/** One match: which agents may play in it, what was allowed before, and the controls for both. */
export function AgentMatchCard({ match, agents, onChange }: Props) {
  const { busy, problem, refusal, run } = useAction(refusals);
  const [saved, setSaved] = useState("");
  const heading = useId();
  const change = (method: string, path: string, body?: unknown, said = t("agents.done")) => {
    setSaved("");
    run(async () => {
      const answer = await request<Agents>(method, `${AGENTS_API}/${path}`, body);
      onChange(answer);
      setSaved(answer.result ? describeResult(answer.result) : said);
    });
  };
  const allow = (body: Grant) => change("PUT", `matches/${match.id}`, body);
  // Nobody can allow anything without these, but always take it back.
  const mayAllow = match.open && agents.access && agents.address !== null;
  const full = match.agents.length >= agents.max_agents;
  return (
    // No landmark, because two matches can have the same name.
    <article className="notice stack" aria-labelledby={heading}>
      <h4 id={heading}>{match.name}</h4>
      {!match.open && <p>{t("agents.thisMatchIsOver")}</p>}
      {match.requests.length > 0 && (
        <AgentRequests
          requests={match.requests}
          busy={busy}
          onAnswer={({ id }, answer) =>
            change("POST", `requests/${id}/${answer}`, undefined, t("agents.declined"))
          }
        />
      )}
      {match.open && match.agents.length === 0 && <p>{t("agents.noAgentHere")}</p>}
      {match.agents.map((agent) => (
        <div key={agent.id}>
          <AgentFacts agent={agent} open={match.open} />
          <div className="row">
            {match.open && agent.state === "active" && (
              <Action
                text="agents.pause"
                agent={agent}
                match={heading}
                busy={busy}
                onPress={() => change("POST", `${agent.id}/pause`)}
              />
            )}
            {mayAllow && agent.state === "paused" && (
              <Action
                text="agents.resume"
                agent={agent}
                match={heading}
                busy={busy}
                onPress={() => change("POST", `${agent.id}/resume`)}
              />
            )}
            <Action
              text="agents.revoke"
              agent={agent}
              match={heading}
              busy={busy}
              onPress={() => change("DELETE", agent.id)}
            />
          </div>
          {mayAllow && (
            <details>
              <summary>
                <Rich text="agents.change" values={{ client: <Name of={agent} /> }} />
              </summary>
              <GrantForm
                // A new one after each change, so that it shows what holds now.
                key={`${agent.ends_at} ${agent.scopes}`}
                agent={agent}
                client={agent.client_id}
                busy={busy}
                onGrant={allow}
              />
            </details>
          )}
        </div>
      ))}
      {mayAllow && !full && (
        // A new one after each grant, so that it is closed and empty again.
        <details key={match.agents.length}>
          <summary>
            {match.agents.length > 0 ? t("agents.allowAnother") : t("agents.allowAnAgent")}
          </summary>
          <GrantForm
            client={
              match.agents.some((one) => one.client_id === agents.client) ? "" : agents.client
            }
            busy={busy}
            onGrant={allow}
          />
        </details>
      )}
      {mayAllow && full && (
        <p className="hint">{t("agents.mostAgents", { count: agents.max_agents })}</p>
      )}
      <p role="status">{saved}</p>
      <p role="alert">{problem}</p>
      {refusal === "agent_access_required" && (
        <p>
          <Link to={STORE}>{t("agents.goToTheStore")}</Link>
        </p>
      )}
      {match.history.length > 0 && (
        <AgentCalls
          match={match.id}
          clients={[...new Set(match.history.map((event) => event.client_id))].sort()}
        />
      )}
      {match.history.length > 0 && <History events={match.history} />}
    </article>
  );
}

/** What became of a request that the player has confirmed. */
function describeResult(result: string): string {
  switch (result) {
    case "accepted":
      return t("agents.confirmed");
    case "rate_limited":
      return t("agents.confirmAgain");
    default:
      return t("agents.confirmedTooLate");
  }
}

function Name({ of }: { of: Pick<Agent, "client_id"> }) {
  return <code translate="no">{of.client_id}</code>;
}

interface ActionProps {
  text: "agents.pause" | "agents.resume" | "agents.revoke";
  agent: Agent;
  /** The ID of the heading, since an agent can play in several matches. */
  match: string;
  busy: boolean;
  onPress: () => void;
}

function Action({ text, agent, match, busy, onPress }: ActionProps) {
  return (
    <button
      type="button"
      className={text === "agents.revoke" ? "button danger" : "button quiet"}
      aria-describedby={match}
      disabled={busy}
      onClick={onPress}
    >
      <Rich text={text} values={{ client: <Name of={agent} /> }} />
    </button>
  );
}

const states = { active: "agents.active", paused: "agents.paused", over: "agents.over" } as const;

function AgentFacts({ agent, open }: { agent: Agent; open: boolean }) {
  return (
    <>
      <p>
        <strong>
          <Name of={agent} />
        </strong>{" "}
        {open ? t(states[agent.state]) : t("agents.noEffect")}
      </p>
      <p>{t("agents.mayDo")}</p>
      <ul>
        {agent.scopes.map((scope) => (
          <li key={scope}>{scopeText(scope)}</li>
        ))}
      </ul>
      {open && (
        <p className="hint">
          {agent.ends_at === null
            ? t("agents.untilTheEnd")
            : t(agent.state === "over" ? "agents.lastedUntil" : "agents.until", {
                time: moment(agent.ends_at),
              })}
        </p>
      )}
    </>
  );
}

interface Grant {
  client_id: string;
  scopes: string[];
  days: number | null;
}

interface FormProps {
  /** The grant to change, if it is not a new one. */
  agent?: Agent;
  client: string;
  busy: boolean;
  onGrant: (grant: Grant) => void;
}

/** The choice that is closest to the end that a grant has, so that a change of something else does not make it endless. */
function lastsNow(agent: Agent | undefined): string {
  if (!agent?.ends_at) {
    return "";
  }
  return Date.parse(agent.ends_at) - Date.now() > 24 * 60 * 60 * 1000 ? "7" : "1";
}

function GrantForm({ agent, client, busy, onGrant }: FormProps) {
  const id = useId();
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    onGrant({
      client_id: agent?.client_id ?? String(form.get("client")).trim(),
      // A control that is disabled is not in the form.
      scopes: [READ, ...form.getAll("scope").map(String)],
      // An empty choice means as long as the match.
      days: Number(form.get("days")) || null,
    });
  }
  return (
    <form className="stack" onSubmit={submit}>
      {!agent && (
        <div>
          <label htmlFor={`${id}client`}>{t("agents.nameOfTheAgent")}</label>
          <input
            id={`${id}client`}
            name="client"
            translate="no"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            required
            maxLength={500}
            defaultValue={client}
            aria-describedby={`${id}hint`}
          />
          <p id={`${id}hint`} className="hint">
            {t("agents.leaveTheNameAsItIs")}
          </p>
        </div>
      )}
      <fieldset>
        <legend>{t("agents.whatMayItDo")}</legend>
        {SCOPES.map(({ scope, text }) => (
          <label key={scope} className="choice">
            <input
              type="checkbox"
              name="scope"
              value={scope}
              disabled={scope === READ}
              defaultChecked={scope === READ || agent?.scopes.includes(scope)}
            />{" "}
            {scope === READ ? t("agents.readAlways") : text}
          </label>
        ))}
      </fieldset>
      <div>
        <label htmlFor={`${id}days`}>{t("agents.howLong")}</label>
        <select id={`${id}days`} name="days" defaultValue={lastsNow(agent)}>
          <option value="">{t("agents.asLongAsTheMatch")}</option>
          <option value="1">{t("agents.oneDay")}</option>
          <option value="7">{t("agents.sevenDays")}</option>
        </select>
      </div>
      <div className="row">
        <button type="submit" className="button" disabled={busy}>
          {agent ? t("agents.saveTheChange") : t("agents.allowIt")}
        </button>
      </div>
    </form>
  );
}

const sentences = {
  granted: "agents.granted",
  changed: "agents.changed",
  paused: "agents.pausedAt",
  resumed: "agents.resumedAt",
  revoked: "agents.revokedAt",
} as const;

function History({ events }: { events: AgentEvent[] }) {
  return (
    <details>
      <summary>{t("agents.history")}</summary>
      <ul>
        {events.map((event) => (
          <li key={`${event.at} ${event.client_id} ${event.action}`}>
            <Rich
              text={sentences[event.action]}
              values={{ time: moment(event.at), client: <Name of={event} /> }}
            />
            {(event.action === "granted" || event.action === "changed") && (
              <>
                {" "}
                {event.ends_at === null
                  ? t("agents.untilTheEnd")
                  : t("agents.until", { time: moment(event.ends_at) })}
                <ul>
                  {event.scopes.map((scope) => (
                    <li key={scope}>{scopeText(scope)}</li>
                  ))}
                </ul>
              </>
            )}
          </li>
        ))}
      </ul>
    </details>
  );
}
