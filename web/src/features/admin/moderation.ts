/** Reports, sanctions, appeals and the cases of moderators, and the words for them. See "Moderation" in docs/design/anti-cheat.md. */

import { formatFacts, formatMoment, formatNumber, t } from "../../i18n";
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
export const LONGEST = 2000;

export const REPORT_REASONS = [
  ["cheating", t("admin.cheating")],
  ["abuse", t("admin.insultsOrHarassment")],
  ["name", t("admin.anOffensiveName")],
  ["other", t("admin.somethingElse")],
] as const;

export const KINDS: Readonly<Record<SanctionKind, string>> = {
  warning: t("admin.warning"),
  unranked: t("admin.removedFromTheRanking"),
  chat_mute: t("admin.mutedInTheChat"),
  suspension: t("admin.suspended"),
  ban: t("admin.banned"),
};

/** What a sanction does, for the player it is against. */
export const EFFECTS: Readonly<Record<SanctionKind, string>> = {
  warning: t("admin.itChangesNothingForNow"),
  unranked: t("admin.youHaveNoRankInThe"),
  chat_mute: t("admin.youCannotSendMessagesInMatches"),
  suspension: t("admin.youCannotPlayUntilItEnds"),
  ban: t("admin.youCannotPlayAnyMore"),
};

/** Texts for the refusals that only these pages get. */
export const REFUSALS: Record<string, string> = {
  not_found: t("admin.thisDoesNotExistOrYou"),
  already_reported: t("admin.youHaveReportedThisPlayerIn"),
  too_many_reports: t("admin.youHaveSentManyReportsToday"),
  seat_changed: t("admin.somebodyElseHasThisSeatNow"),
  invalid_text: t("admin.writeSomethingWithAtMostCharacters", { most: LONGEST }),
  invalid_sanction: t("admin.aSanctionLastsFrom1To"),
  not_in_force: t("admin.thisSanctionIsOverAlready"),
  already_appealed: t("admin.youHaveAppealedAgainstThisAlready"),
  own_report: t("admin.youMadeThisReportSoSomebody"),
  own_sanction: t("admin.youIssuedThisSanctionSoSomebody"),
  already_decided: t("admin.somebodyHasDecidedThisAlready"),
};

const WORDS = new Map([
  ["open", t("admin.waiting")],
  ["actioned", t("admin.actedOn")],
  ["dismissed", t("admin.dismissed")],
  ["granted", t("admin.granted")],
  ["rejected", t("admin.rejected")],
  // Signals, see internal/anticheat.
  ["hidden_targets", t("admin.manyOrdersAtTargetsThatAre")],
  ["constant_pace", t("admin.ordersAtAConstantPace")],
  ["no_rest", t("admin.daysOfPlayWithoutARest")],
  ["one_sided_trades", t("admin.oneSidedTradesWithOnePartner")],
  ["malformed_messages", t("admin.malformedMessages")],
  // The audit trail.
  ["account.find", t("admin.searchedForTheAccount")],
  ["case.open", t("admin.openedTheCase")],
  ["evidence.open", t("admin.lookedAtTheEvidenceOfA")],
  ["sanction.issue", t("admin.issuedASanction")],
  ["sanction.lift", t("admin.liftedASanction")],
  ["report.decide", t("admin.decidedAboutAReport")],
  ["signals.review", t("admin.markedSignalsAsLookedAt")],
  ["appeal.decide", t("admin.decidedAboutAnAppeal")],
  ["role.set", t("admin.anOperatorChangedTheRole")],
  ["entitlement.grant", t("admin.anOperatorGaveAPaidRight")],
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

const INTERNAL = new Set(["match", "report", "sanction", "appeal", "source"]);

function factText(key: string, value: unknown): string {
  if (typeof value !== "string") {
    return formatNumber(Number(value));
  }
  return key.endsWith("_at") ? moment(value) : wordsFor(value);
}

/** Writes the facts of a signal or an event of the audit trail in one line. IDs are left out. */
export function facts(details: Record<string, unknown>): string {
  const all = Object.entries(details)
    .filter(([key, value]) => !INTERNAL.has(key) && value !== null && value !== "")
    .map(([key, value]) =>
      t("admin.fact", { name: key.replaceAll("_", " "), value: factText(key, value) }),
    );
  return formatFacts(all, ", ");
}

/** Until when a sanction lasts, or how it ended. */
export function lasts(one: Pick<OwnSanction, "ends_at" | "lifted_at" | "kind">): string {
  if (one.lifted_at) {
    return t("admin.liftedOn", { liftedat: moment(one.lifted_at) });
  }
  if (one.ends_at) {
    return t("admin.until", { endsat: moment(one.ends_at) });
  }
  return one.kind === "warning" ? "" : t("admin.withoutAnEnd");
}

/** A time of the server in the words of the player's own place. */
export function moment(time: string): string {
  return formatMoment(new Date(time));
}
