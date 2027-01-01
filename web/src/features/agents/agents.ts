import type { JsonValue } from "@bufbuild/protobuf";
import { t } from "../../i18n";
import type { MatchStatus } from "../lobby/lobby";

/** Where a player says which agents may play. */
export const AGENTS = "/agents";
/** How to do that, step by step. */
export const AGENTS_GUIDE = "/agents/guide";
/** The routes behind the page, see docs/design/architecture.md. */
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

/** Something that gives land away, and that an agent cannot do unless the player confirms it. */
export interface AgentRequest {
  id: string;
  client_id: string;
  shown: {
    kind: "propose" | "counter" | "accept" | "conference";
    /** The other nation. Missing for a conference. */
    nation?: string;
    /** Messages TreatyTerm. The sender in them is the nation of the player. */
    terms?: JsonValue[];
    /** A message PeaceConference. */
    conference?: JsonValue;
  };
  created_at: string;
  expires_at: string;
  /** The player has confirmed it, and the match has not answered. */
  confirmed: boolean;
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
  /** The oldest first. */
  requests: AgentRequest[];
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
  /** What the match answered, by the name of the result, if the player has just confirmed a request. */
  result?: string;
}

/** One order of an agent, or all calls of one kind in an hour that were no orders. */
export interface AgentCall {
  id: string;
  client_id: string;
  /** The name of the tool, one of a fixed list. */
  tool: string;
  /** What became of it, see calls.ts. */
  outcome: string;
  /** Only keys, numbers and IDs. What the agent wrote is in the chat. */
  arguments: Record<string, unknown>;
  calls: number;
  first_at: string;
  last_at: string;
}

export interface AgentBudget {
  budget: "reads" | "actions" | "chat";
  left: number;
  most: number;
  full_in_seconds: number;
}

export interface AgentCalls {
  /** The newest first. */
  calls: AgentCall[];
  /** What to ask for as "before" to get older ones. Null if there are none. */
  next: string | null;
  /** Null if the match is not running on the server that was asked. */
  budgets: AgentBudget[] | null;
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
  request_answered: t("agents.requestAnswered"),
  match_not_running: t("agents.matchNotRunning"),
  too_many_agents: t("agents.tooManyAgents"),
  too_many_changes: t("agents.tooManyChanges"),
};
