import type { Case, OwnSanction, Report, Sanction, Signal } from "./moderation";

export const ACCOUNT = "01890a5d-ac96-774b-bcce-b302099a8001";
export const MATCH = {
  id: "01890a5d-ac96-774b-bcce-b302099a8057",
  name: "Friday game",
  status: "finished",
};
const NOW = "2026-10-05T10:00:00Z";

export function ownSanction(changes: Partial<OwnSanction> = {}): OwnSanction {
  return {
    id: "s1",
    kind: "chat_mute",
    reason: "Insults",
    starts_at: NOW,
    ends_at: null,
    lifted_at: null,
    in_force: true,
    appeal: null,
    ...changes,
  };
}

export function sanction(changes: Partial<Sanction> = {}): Sanction {
  return { ...ownSanction(), issued_by: "Mod", own: false, appeal: null, ...changes };
}

export function report(changes: Partial<Report> = {}): Report {
  return {
    id: "r1",
    reason: "abuse",
    details: "Bad words",
    status: "open",
    created_at: NOW,
    reporter: "Bob",
    own: false,
    match: MATCH,
    ...changes,
  };
}

export function signal(changes: Partial<Signal> = {}): Signal {
  return {
    id: "g1",
    kind: "no_rest",
    weight: 40,
    evidence: { hours: 72, commands: 1234 },
    created_at: NOW,
    reviewed: false,
    match: MATCH,
    ...changes,
  };
}

export function newCase(changes: Partial<Case> = {}): Case {
  return {
    account: ACCOUNT,
    name: "Mallory",
    status: "active",
    created_at: NOW,
    reports: [],
    signals: [],
    sanctions: [],
    history: [],
    ...changes,
  };
}
