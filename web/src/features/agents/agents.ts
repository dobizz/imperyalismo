import { t } from "../../i18n";
import type { MatchStatus } from "../lobby/lobby";

/** Where a player says which agents may play. */
export const AGENTS = "/agents";
/** The routes behind it, see docs/design/architecture.md. */
export const AGENTS_API = "/api/agents";

export interface Agent {
  id: string;
  /** The name of the agent at the login service. */
  client_id: string;
  scopes: string[];
  state: "active" | "paused" | "over";
  granted_at: string;
  /** Null for a grant that lasts as long as the match. */
  ends_at: string | null;
}

export interface AgentEvent {
  action: "granted" | "changed" | "paused" | "resumed" | "revoked";
  client_id: string;
  scopes: string[];
  ends_at: string | null;
  at: string;
}

export interface AgentMatch {
  id: string;
  name: string;
  status: MatchStatus;
  tutorial: boolean;
  /** The player still plays in it. Without that no grant has any effect. */
  open: boolean;
  agents: Agent[];
  /** The newest first. */
  history: AgentEvent[];
}

export interface Agents {
  /** Where agents connect. Null while agent access is switched off. */
  address: string | null;
  /** The name that agents have which bring none of their own. */
  client: string;
  /** The player has paid for agent access. */
  access: boolean;
  max_agents: number;
  matches: AgentMatch[];
}

/** Part of every grant. */
export const READ = "game:read";

/** What a player can allow, in the order of the page. */
export const SCOPES = [
  { scope: READ, text: t("agents.read") },
  { scope: "game:economy", text: t("agents.economy") },
  { scope: "game:military", text: t("agents.military") },
  { scope: "game:diplomacy", text: t("agents.diplomacy") },
  { scope: "game:chat", text: t("agents.chat") },
] as const;

export const scopeText = (scope: string) =>
  SCOPES.find((one) => one.scope === scope)?.text ?? t("agents.somethingUnknown");

/** Why the server refuses a change. */
export const refusals = {
  agents_off: t("agents.agentsOff"),
  agent_access_required: t("agents.accessRequired"),
  invalid_client: t("agents.invalidClient"),
  invalid_scopes: t("agents.invalidScopes"),
  not_found: t("agents.notFound"),
  too_many_agents: t("agents.tooManyAgents"),
  too_many_changes: t("agents.tooManyChanges"),
};
