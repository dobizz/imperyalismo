/** Reports, sanctions, appeals and the cases of moderators, and the words for them. See "Moderation" in docs/design/anti-cheat.md. */
import { matchApi } from "../lobby/lobby";

export type SanctionKind = "warning" | "unranked" | "chat_mute" | "suspension" | "ban";
export type AppealStatus = "open" | "granted" | "rejected";

/** A sanction as the player it is against sees it. Times are in ISO 8601. */
export interface OwnSanction {
  id: string;
  kind: SanctionKind;
  reason: string;
  starts_at: string;
  /** Null for one without an end. */
  ends_at: string | null;
  lifted_at: string | null;
  in_force: boolean;
  /** Null if the player has not appealed. */
  appeal: AppealStatus | null;
}

export interface Appeal {
  id: string;
  text: string;
  status: AppealStatus;
  created_at: string;
  decided_at: string | null;
}

export interface Sanction extends Omit<OwnSanction, "appeal"> {
  /** Null for a moderator without a name or whose account is gone. */
  issued_by: string | null;
  /** The moderator who looks issued it. */
  own: boolean;
  appeal: Appeal | null;
}

export interface MatchRef {
  id: string;
  name: string;
  status: string;
}

export interface Report {
  id: string;
  reason: string;
  details: string;
  status: "open" | "actioned" | "dismissed";
  created_at: string;
  reporter: string | null;
  /** The moderator who looks made it. */
  own: boolean;
  match: MatchRef | null;
}

export interface Signal {
  id: string;
  kind: string;
  weight: number;
  evidence: Record<string, unknown>;
  created_at: string;
  reviewed: boolean;
  match: MatchRef | null;
}

export interface AuditEvent {
  action: string;
  /** Null for an operator, and for a moderator who is gone. */
  actor: string | null;
  details: Record<string, unknown>;
  created_at: string;
}

export interface Case {
  account: string;
  name: string | null;
  status: "active" | "suspended" | "banned";
  created_at: string;
  reports: Report[];
  signals: Signal[];
  sanctions: Sanction[];
  history: AuditEvent[];
}

export interface CaseSummary {
  account: string;
  name: string | null;
  reports: number;
  signals: number;
  weight: number;
  appeals: number;
  since: string;
}

export interface Evidence {
  match: MatchRef;
  tick: number;
  log_gone: boolean;
  seat_no: number | null;
  nation: string | null;
  hashes: number;
  commands: {
    source: string;
    count: number;
    first_tick: number;
    last_tick: number;
    first_at: string;
    last_at: string;
  }[];
  chat: { private: boolean; text: string; sent_at: string }[];
}

export const OWN_SANCTIONS = "/api/account/sanctions";
export const appealApi = (sanction: string) => `${OWN_SANCTIONS}/${sanction}/appeal`;
export const reportApi = (match: string) => `${matchApi(match)}/reports`;
export const CASES = "/api/admin/cases";
export const FIND = "/api/admin/accounts/find";
export const caseApi = (account: string) => `${CASES}/${account}`;
export const evidenceApi = (account: string, match: string) =>
  `${caseApi(account)}/matches/${match}`;

export const CASES_PAGE = "/admin";
export const casePage = (account: string) => `/admin/cases/${account}`;

/** The most characters of a report, a reason or an appeal. The server decides. */
export const LONGEST = "2,000";

export const REPORT_REASONS = [
  ["cheating", "Cheating"],
  ["abuse", "Insults or harassment"],
  ["name", "An offensive name"],
  ["other", "Something else"],
] as const;

export const KINDS: Readonly<Record<SanctionKind, string>> = {
  warning: "Warning",
  unranked: "Removed from the ranking",
  chat_mute: "Muted in the chat",
  suspension: "Suspended",
  ban: "Banned",
};

/** What a sanction does, for the player it is against. */
export const EFFECTS: Readonly<Record<SanctionKind, string>> = {
  warning: "It changes nothing for now.",
  unranked: "You have no rank in the results of matches that end in this time.",
  chat_mute: "You cannot send messages in matches.",
  suspension: "You cannot play until it ends.",
  ban: "You cannot play any more.",
};

/** Texts for the refusals that only these pages get. */
export const REFUSALS: Record<string, string> = {
  not_found: "This does not exist, or you cannot see it.",
  already_reported: "You have reported this player in this match already. We will look at it.",
  too_many_reports: "You have sent many reports today. Please try again tomorrow.",
  seat_changed: "Somebody else has this seat now. Look at the list again.",
  invalid_text: `Write something, with at most ${LONGEST} characters.`,
  invalid_sanction: "A sanction lasts from 1 to 365 days. Only a suspension needs a length.",
  not_in_force: "This sanction is over already.",
  already_appealed: "You have appealed against this already.",
  own_report: "You made this report, so somebody else decides about it.",
  own_sanction: "You issued this sanction, so somebody else decides about the appeal.",
  already_decided: "Somebody has decided this already.",
};

const WORDS = new Map([
  ["open", "Waiting"],
  ["actioned", "Acted on"],
  ["dismissed", "Dismissed"],
  ["granted", "Granted"],
  ["rejected", "Rejected"],
  // Signals, see internal/anticheat.
  ["hidden_targets", "Many orders at targets that are hidden or missing"],
  ["constant_pace", "Orders at a constant pace"],
  ["no_rest", "Days of play without a rest"],
  ["one_sided_trades", "One-sided trades with one partner"],
  ["malformed_messages", "Malformed messages"],
  // The audit trail.
  ["account.find", "Searched for the account"],
  ["case.open", "Opened the case"],
  ["evidence.open", "Looked at the evidence of a match"],
  ["sanction.issue", "Issued a sanction"],
  ["sanction.lift", "Lifted a sanction"],
  ["report.decide", "Decided about a report"],
  ["signals.review", "Marked signals as looked at"],
  ["appeal.decide", "Decided about an appeal"],
  ["role.set", "An operator changed the role"],
]);

/** The words for a key of the server, or the key itself if it is newer than this client. */
export function wordsFor(key: string): string {
  return (
    WORDS.get(key) ??
    REPORT_REASONS.find(([reason]) => reason === key)?.[1] ??
    (KINDS as Partial<Record<string, string>>)[key] ??
    key.replaceAll("_", " ")
  );
}

const INTERNAL = new Set(["match", "report", "sanction", "appeal"]);

/** Writes the facts of a signal or an event of the audit trail in one line. IDs are left out. */
export function facts(details: Record<string, unknown>): string {
  return Object.entries(details)
    .filter(([key, value]) => !INTERNAL.has(key) && value !== null && value !== "")
    .map(([key, value]) => {
      const text = typeof value === "string" ? wordsFor(value) : Number(value).toLocaleString("en");
      return `${key.replaceAll("_", " ")}: ${text}`;
    })
    .join(", ");
}

/** Until when a sanction lasts, or how it ended. */
export function lasts(one: Pick<OwnSanction, "ends_at" | "lifted_at" | "kind">): string {
  if (one.lifted_at) {
    return `Lifted on ${moment(one.lifted_at)}`;
  }
  if (one.ends_at) {
    return `Until ${moment(one.ends_at)}`;
  }
  return one.kind === "warning" ? "" : "Without an end";
}

/** A time of the server in the words of the player's own place. */
export function moment(time: string): string {
  return new Date(time).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
}
