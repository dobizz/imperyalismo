import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { explain, isRefusal } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { usePolled } from "../lobby/usePolled";
import { STORE } from "../store/store";
import { AgentMatchCard } from "./AgentMatchCard";
import { AGENTS_API, AGENTS_GUIDE, type Agents } from "./agents";

const PAUSE = 30_000;

/** Which agents may play for the player, in which match and how far. The server decides. This page only asks. */
export function AgentsScreen() {
  const { data, error, update } = usePolled<Agents>(AGENTS_API, PAUSE);
  return (
    <>
      <PageHeading>{t("agents.aiAgents")}</PageHeading>
      <p>{t("agents.anAiAgentIsAProgram")}</p>
      <p>
        <Rich
          text="agents.readTheGuide"
          values={{ guide: <Link to={AGENTS_GUIDE}>{t("guide.title")}</Link> }}
        />
      </p>
      {!data && error === undefined && <p role="status">{t("agents.loading")}</p>}
      {error !== undefined && (
        <p role="alert">
          {isRefusal(error) ? explain(error) : t("agents.theGameServerCannotBeReached")}
        </p>
      )}
      {data && <Obstacle agents={data} />}
      {data?.address && data.access && <Connect address={data.address} client={data.client} />}
      {data && (
        <>
          <Notes />
          <section aria-labelledby="agent-matches">
            <h3 id="agent-matches">{t("agents.yourMatches")}</h3>
            {data.matches.length === 0 && <p>{t("agents.noMatches")}</p>}
            {data.matches.map((match) => (
              <AgentMatchCard key={match.id} match={match} agents={data} onChange={update} />
            ))}
          </section>
        </>
      )}
    </>
  );
}

/** Why no agent can play now, whatever is allowed below. */
function Obstacle({ agents }: { agents: Agents }) {
  if (!agents.address) {
    return <p className="notice">{t("agents.switchedOff")}</p>;
  }
  return agents.access ? null : (
    <p className="notice">
      {t("agents.yourAccountHasNoAgentAccess")} <Link to={STORE}>{t("agents.goToTheStore")}</Link>
    </p>
  );
}

function Connect({ address, client }: { address: string; client: string }) {
  return (
    <section aria-labelledby="connect">
      <h3 id="connect">{t("agents.howToConnect")}</h3>
      <ol>
        <li>
          {t("agents.addThisAddress")}
          <ToCopy id="agent-address" label={t("agents.address")} value={address} />
          <ToCopy id="agent-client" label={t("agents.clientId")} value={client} />
          <p className="hint">{t("agents.noSecret")}</p>
        </li>
        <li>{t("agents.signInWhenItAsks")}</li>
        <li>{t("agents.thenAllowIt")}</li>
      </ol>
      <p className="hint">
        <Rich
          text="agents.yourAgentShowsItsName"
          values={{ client: <code translate="no">{client}</code> }}
        />
      </p>
    </section>
  );
}

function ToCopy({ id, label, value }: { id: string; label: string; value: string }) {
  return (
    <>
      <label htmlFor={id}>{label}</label>
      <div className="row">
        <input
          id={id}
          readOnly
          translate="no"
          value={value}
          onFocus={(event) => event.currentTarget.select()}
        />
      </div>
    </>
  );
}

function Notes() {
  return (
    <section aria-labelledby="agent-notes">
      <h3 id="agent-notes">{t("agents.whatToKnow")}</h3>
      <ul>
        <li>{t("agents.itPlaysInYourName")}</li>
        <li>{t("agents.itSeesOnlyWhatYouSee")}</li>
        <li>{t("agents.othersSeeALabel")}</li>
        <li>{t("agents.youCanStopItAtAnyTime")}</li>
      </ul>
    </section>
  );
}
