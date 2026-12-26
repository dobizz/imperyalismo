/** What the player should hear of vassals and annexed nations, found by comparing two views. See alerts.ts. */
import { DiplomaticCause } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { hasWorse } from "./treatyAlerts";

export type VassalAlertKind =
  /** The player's nation is a vassal, or has one. */
  | "becameVassal"
  | "gotVassal"
  /** It is free again, or has lost a vassal. The view does not always say why. */
  | "freed"
  | "vassalLost"
  | "brokeAway"
  /** The overlord did not answer the call, or the player as overlord did not. */
  | "unprotected"
  | "notProtected"
  /** The player's nation was annexed, has annexed another, or a third one was annexed. */
  | "ended"
  | "gained"
  | "annexed";

export interface VassalEvent {
  readonly kind: VassalAlertKind;
  readonly nation: string;
  /** Who annexed a third nation. */
  readonly overlord?: string;
}

export function vassalEvents(before: View, now: View): VassalEvent[] {
  const events: VassalEvent[] = [];
  const own = now.nation;
  if (before.vassals === now.vassals && before.annexed === now.annexed) {
    return events;
  }
  for (const [nation, { by }] of now.annexed) {
    if (before.annexed.has(nation)) {
      continue;
    }
    if (nation === own) {
      events.push({ kind: "ended", nation: by });
    } else if (by === own) {
      events.push({ kind: "gained", nation });
    } else {
      events.push({ kind: "annexed", nation, overlord: by });
    }
  }
  for (const [nation, { overlord }] of before.vassals) {
    if (now.vassals.get(nation)?.overlord === overlord || now.annexed.has(nation)) {
      continue;
    }
    if (nation === own) {
      const refused = hasWorse(before, now, overlord, "causes", DiplomaticCause.CALL_REFUSED);
      events.push({ kind: refused ? "unprotected" : "freed", nation: overlord });
    } else if (overlord === own) {
      events.push({ kind: whyLost(before, now, nation), nation });
    }
  }
  for (const [nation, { overlord }] of now.vassals) {
    if (before.vassals.get(nation)?.overlord === overlord) {
      continue;
    }
    if (nation === own) {
      events.push({ kind: "becameVassal", nation: overlord });
    } else if (overlord === own) {
      events.push({ kind: "gotVassal", nation });
    }
  }
  return events;
}

function whyLost(before: View, now: View, nation: string): VassalAlertKind {
  const { CALL_REFUSED, TREATY_BROKEN } = DiplomaticCause;
  if (hasWorse(before, now, nation, "causes", CALL_REFUSED)) {
    return "notProtected";
  }
  const byOther =
    hasWorse(before, now, nation, "causes", TREATY_BROKEN) &&
    !hasWorse(before, now, now.nation, "reputationCauses", TREATY_BROKEN);
  return byOther ? "brokeAway" : "vassalLost";
}
