import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { usePolled } from "../lobby/usePolled";
import { AGENTS, AGENTS_API } from "./agents";

const PAUSE = 60_000;

/** Says in a match that an agent has asked for something that only the player can confirm, and where. */
export function AgentAsks({ match }: { match: string }) {
  const { data } = usePolled<{ waiting: number }>(`${AGENTS_API}/matches/${match}/requests`, PAUSE);
  return (
    <span role="status">
      {data && data.waiting > 0 && <Link to={AGENTS}>{t("agents.yourAgentAsks")}</Link>}
    </span>
  );
}
