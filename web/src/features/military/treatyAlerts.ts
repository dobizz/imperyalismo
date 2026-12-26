/** What the player should hear of treaties, found by comparing two views. See alerts.ts. */
import {
  type CausePoints,
  DiplomaticCause,
  type Treaty,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { TreatySide } from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { View } from "../../net/view";
import { atWar } from "../units/orders";

export type TreatyAlertKind =
  /** Somebody proposes, or answers a proposal of the player with another. */
  | "proposal"
  | "counter"
  /** What became of a proposal of the player. If it is closed, the view does not say how it was answered. */
  | "accepted"
  | "declined"
  | "lapsed"
  | "closed"
  /** The player has not answered in time. */
  | "missed"
  | "broken";

export interface TreatyEvent {
  readonly kind: TreatyAlertKind;
  readonly nation: string;
}

/** Names a treaty of the player's nation: the other nation, and the number between the two. */
export const treatyKey = ({ nation, number }: Pick<Treaty, "nation" | "number">) =>
  `${nation} ${number}`;

export const isNewWar = (before: View, now: View, nation: string) =>
  atWar(now, nation) && !atWar(before, nation);

/** A war, an annexation and a lost game end all proposals with a nation, and are news themselves. */
const endsAll = (before: View, now: View, nation: string) =>
  isNewWar(before, now, nation) ||
  (now.annexed.has(nation) && !before.annexed.has(nation)) ||
  (now.eliminated.has(nation) && !before.eliminated.has(nation));

/** `closed` are the proposals that the player withdraws or declines. */
export function treatyEvents(before: View, now: View, closed: ReadonlySet<string>): TreatyEvent[] {
  const events = brokenEvents(before, now);
  if (before.treaties === now.treaties) {
    return events;
  }
  const add = (kind: TreatyAlertKind, nation: string) => events.push({ kind, nation });
  const known = new Set(before.treaties.map(treatyKey));
  const current = new Map(now.treaties.map((treaty) => [treatyKey(treaty), treaty]));
  const fresh = now.treaties.filter(
    (treaty) => !treaty.signed && !treaty.proposed && !known.has(treatyKey(treaty)),
  );
  const countered = new Set<string>();
  for (const treaty of before.treaties) {
    const { nation, signed, proposed, lapseTick } = treaty;
    const key = treatyKey(treaty);
    const next = current.get(key);
    if (signed || (next && !next.signed) || closed.has(key) || endsAll(before, now, nation)) {
      continue;
    }
    if (!proposed) {
      if (!next && now.tick >= lapseTick) {
        add("missed", nation);
      }
    } else if (next) {
      add("accepted", nation);
    } else if (fresh.some((one) => one.nation === nation)) {
      countered.add(nation);
    } else if (now.tick >= lapseTick) {
      add("lapsed", nation);
    } else {
      const accepted = wasCarriedOut(treaty, before, now);
      add(accepted === undefined ? "closed" : accepted ? "accepted" : "declined", nation);
    }
  }
  for (const { nation } of fresh) {
    add(countered.has(nation) ? "counter" : "proposal", nation);
  }
  return events;
}

/**
 * Whether a proposal of the player that is gone was signed. One whose terms are all carried out with the signature
 * never shows as a treaty in force, so this looks at what it would have brought. Undefined if nothing tells.
 */
function wasCarriedOut({ nation, clauses }: Treaty, before: View, now: View): boolean | undefined {
  /** What the player gets back if it was declined, and what if it was signed, by good. */
  const back = new Map<string, readonly [bigint, bigint]>();
  for (const { term: about } of clauses) {
    const term = about?.term;
    switch (term?.case) {
      case "peace":
        return atWar(before, nation) && !atWar(now, nation);
      case "technology":
        if (term.value.giver === TreatySide.OTHER) {
          return now.technology?.known.has(term.value.technology) ?? false;
        }
        break;
      case "payment": {
        const { asset, payer, afterHours } = term.value;
        if (afterHours > 0) {
          return false;
        }
        const [good, amount] =
          asset.case === "good" ? [asset.value.good, asset.value.amount] : ["", asset.value ?? 0n];
        const [held, due] = back.get(good) ?? [0n, 0n];
        back.set(good, payer === TreatySide.SENDER ? [held + amount, due] : [held, due + amount]);
        break;
      }
      default:
        return false; // It would last, and so would the treaty.
    }
  }
  const has = ({ economy }: View, good: string) =>
    (good === "" ? economy?.finances.money : economy?.stock.get(good)) ?? 0n;
  for (const [good, [held, due]] of back) {
    if (held !== due) {
      // The economy may have moved some of it in the same tick, so the nearer one counts.
      const change = has(now, good) - has(before, good);
      const away = (from: bigint) => (change > from ? change - from : from - change);
      return away(due) < away(held);
    }
  }
  return undefined;
}

const pointsOf = (wanted: DiplomaticCause, causes: readonly CausePoints[] = []) =>
  causes.find(({ cause }) => cause === wanted)?.points ?? 0;

/** Whether something has just made the relation with a nation, or its reputation, worse. */
export const hasWorse = (
  before: View,
  now: View,
  nation: string,
  part: "causes" | "reputationCauses",
  cause: DiplomaticCause,
) =>
  pointsOf(cause, now.relations.get(nation)?.[part]) <
  pointsOf(cause, before.relations.get(nation)?.[part]);

/**
 * Treaties that others have broken. A war or a notice of war that breaks them is news itself, and so is a vassal that
 * breaks away.
 */
function brokenEvents(before: View, now: View): TreatyEvent[] {
  const worse = (nation: string, part: "causes" | "reputationCauses") =>
    hasWorse(before, now, nation, part, DiplomaticCause.TREATY_BROKEN);
  const noticeFrom = (view: View, nation: string) =>
    view.obligations?.notices.some((one) => !one.given && one.nation === nation) ?? false;
  if (before.relations === now.relations || worse(now.nation, "reputationCauses")) {
    return []; // The player's nation has broken its word itself.
  }
  return [...now.relations.keys()]
    .filter(
      (nation) =>
        worse(nation, "causes") &&
        !isNewWar(before, now, nation) &&
        (now.vassals.has(nation) || before.vassals.get(nation)?.overlord !== now.nation) &&
        (noticeFrom(before, nation) || !noticeFrom(now, nation)),
    )
    .map((nation) => ({ kind: "broken", nation }));
}
