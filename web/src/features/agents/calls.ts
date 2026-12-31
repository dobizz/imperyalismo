import { type MessageKey, t } from "../../i18n";
import type { AgentBudget } from "./agents";

/** What became of a call, by the name that the server has for it. See "Call log" in docs/design/mcp-server.md. */
const outcomes = {
  answered: "agents.wasAnswered",
  accepted: "agents.wasAccepted",
  done: "agents.wasDone",
  awaits_player: "agents.waitsForYou",
  declined_by_player: "agents.wasDeclined",
  expired: "agents.wasNotAnswered",
  malformed: "agents.wasMalformed",
  invalid_target: "agents.hadNoTarget",
  not_able: "agents.wasNotAble",
  invalid_text: "agents.hadABadText",
  invalid_nation: "agents.hadABadNation",
  forbidden: "agents.wasForbidden",
  limited_reads: "agents.readTooFast",
  limited_actions: "agents.actedTooFast",
  limited_chat: "agents.wroteTooFast",
  limited_dry_runs: "agents.triedTooFast",
  limited_requests: "agents.askedTooMuch",
  wrong_arguments: "agents.hadWrongArguments",
  missing_scope: "agents.wasNotAllowed",
  cannot_be_tried: "agents.cannotBeTried",
  no_grant: "agents.mayNotPlay",
  not_running: "agents.wasNotRunning",
  wrong_id: "agents.hadNoId",
  id_used: "agents.usedAnIdTwice",
  forgotten: "agents.wasForgotten",
  failed: "agents.failed",
  no_answer: "agents.tookTooLong",
} as const satisfies Record<string, MessageKey>;

/** The server may be newer than this page. */
export const becameOf = (outcome: string) =>
  t(
    Object.hasOwn(outcomes, outcome)
      ? outcomes[outcome as keyof typeof outcomes]
      : "agents.somethingElse",
  );

const budgets = {
  reads: "agents.readsLeft",
  actions: "agents.actionsLeft",
  chat: "agents.messagesLeft",
} as const satisfies Record<AgentBudget["budget"], MessageKey>;

export const budgetText = ({ budget, left, most }: AgentBudget) =>
  t(budgets[budget], { left, most });

/** Why the server does not show the log. */
export const refusedLog = {
  rate_limited: t("agents.askedForTheLogTooOften"),
  internal: t("agents.theLogDidNotCome"),
};
