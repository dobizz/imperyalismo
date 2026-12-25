/** What the player should hear of minor nations, found by comparing two views. See alerts.ts. */
import { MinorFate } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";

export type MinorAlertKind =
  /** The player's nation could not pay a subsidy, which has ended. */
  | "unpaid"
  /** One has joined the player's nation, or another one although the player courted it. */
  | "minorJoined"
  | "minorLost";

export interface MinorEvent {
  readonly kind: MinorAlertKind;
  readonly nation: string;
}

export function minorEvents(before: View, now: View): MinorEvent[] {
  const events: MinorEvent[] = [];
  if (before.minorNations === now.minorNations) {
    return events;
  }
  for (const [nation, { fate, unpaid }] of now.minorNations) {
    const old = before.minorNations.get(nation);
    if (!old) {
      continue; // The player has just learnt of it.
    }
    if (unpaid && !old.unpaid) {
      events.push({ kind: "unpaid", nation });
    }
    if (fate !== old.fate && fate === MinorFate.JOINED_VIEWER) {
      events.push({ kind: "minorJoined", nation });
    } else if (fate !== old.fate && fate === MinorFate.JOINED_OTHER) {
      events.push({ kind: "minorLost", nation });
    }
  }
  return events;
}
