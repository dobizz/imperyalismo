/** What the player should hear of nations that lose the game, and of what keeps the own one from it. See alerts.ts. */
import { FlowReason } from "../../net/gen/imperyalismo/v1/server_pb";
import { flowKey, type View } from "../../net/view";

export type FallAlertKind =
  /** Goods of the player were sold, because the nation would have gone bankrupt. */
  | "sold"
  /** Another nation has lost the game, and has no land or is a minor nation now. */
  | "lost"
  | "lostToMinor";

export interface FallEvent {
  readonly kind: FallAlertKind;
  readonly nation?: string;
}

const SALE = flowKey({ good: "", reason: FlowReason.LIQUIDATION });
const hasSold = ({ economy }: View) => economy?.flows.has(SALE) ?? false;

export function fallEvents(before: View, now: View): FallEvent[] {
  const events: FallEvent[] = [];
  if (hasSold(now) && !hasSold(before)) {
    events.push({ kind: "sold" });
  }
  if (before.eliminated === now.eliminated) {
    return events;
  }
  for (const nation of now.eliminated.keys()) {
    // An annexation is news itself.
    if (!before.eliminated.has(nation) && !now.annexed.has(nation)) {
      events.push({ kind: now.minorNations.has(nation) ? "lostToMinor" : "lost", nation });
    }
  }
  return events;
}
