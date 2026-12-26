/** What the player should hear of the Congress, found by comparing two views. See alerts.ts. */
import {
  type Resolution,
  ResolutionKind,
  ResolutionVerdict,
} from "../../net/gen/imperyalismo/v1/congress_pb";
import type { View } from "../../net/view";

export type CongressAlertKind =
  /** A vote begins, on something else or on the player's own nation. */
  | "vote"
  | "accused"
  /** How a vote ended. */
  | "adopted"
  | "adoptedAgainst"
  | "rejected"
  | "voteLapsed"
  /** The embargo on the player's own nation is over. */
  | "embargoOver";

export interface CongressEvent {
  readonly kind: CongressAlertKind;
  /** The nation that the resolution is about. */
  readonly nation?: string;
}

const embargoed = ({ congress, nation }: View) =>
  congress?.inForce?.kind === ResolutionKind.EMBARGO && congress.inForce.nation === nation;

function resultOf(verdict: ResolutionVerdict, about: Resolution | undefined, own: string) {
  switch (verdict) {
    case ResolutionVerdict.ADOPTED:
      return about?.nation === own ? "adoptedAgainst" : "adopted";
    case ResolutionVerdict.REJECTED:
      return "rejected";
    default:
      return "voteLapsed";
  }
}

export function congressEvents(before: View, now: View): CongressEvent[] {
  const [old, congress] = [before.congress, now.congress];
  const events: CongressEvent[] = [];
  if (!old || !congress || old === congress) {
    return events;
  }
  const { motion, last } = congress;
  if (motion && !old.motion && motion.proposer !== now.nation) {
    const kind = motion.nation === now.nation ? "accused" : "vote";
    events.push({ kind, nation: motion.nation });
  }
  if (last && last.tick !== old.last?.tick) {
    const kind = resultOf(last.verdict, last.resolution, now.nation);
    events.push({ kind, nation: last.resolution?.nation ?? "" });
  }
  if (embargoed(before) && !embargoed(now)) {
    events.push({ kind: "embargoOver" });
  }
  return events;
}
