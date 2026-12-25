/** What the player should hear of peace conferences, found by comparing two views. See alerts.ts. */
import type { PeaceConference } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { atWar } from "../units/orders";

export type TalksAlertKind =
  /** One on the player's nation has opened. */
  | "talks"
  /** One has opened that the player can join. */
  | "talksJoin"
  /** The demands on the player's nation are others. */
  | "talksDemands"
  /** How one ended: with peace for the player, or only for others, by a refusal, or because nobody was left. */
  | "talksPeace"
  | "talksMissed"
  | "talksRefused"
  | "talksLapsed";

export interface TalksEvent {
  readonly kind: TalksAlertKind;
  /** The nation that the conference is on, or empty for the player's own. */
  readonly nation: string;
}

const pointsOn = ({ peaceTalks }: View, nation: string) =>
  peaceTalks?.points.find((one) => one.nation === nation);

/** The demands without what would become of them, which changes with the war. */
const demandsOf = ({ parties }: PeaceConference) =>
  JSON.stringify(
    parties.map(({ nation, provinces, money }) => [
      nation,
      String(money),
      ...provinces.map(({ province }) => province),
    ]),
  );

export function talksEvents(before: View, now: View): TalksEvent[] {
  if (before.peaceTalks === now.peaceTalks) {
    return [];
  }
  const own = now.nation;
  const known = new Map(before.peaceTalks?.conferences.map((one) => [one.nation, one]));
  const events: TalksEvent[] = [];
  for (const conference of now.peaceTalks?.conferences ?? []) {
    const { nation, parties } = conference;
    const old = known.get(nation);
    known.delete(nation);
    if (nation === own) {
      if (!old) {
        events.push({ kind: "talks", nation: "" });
      } else if (demandsOf(old) !== demandsOf(conference)) {
        events.push({ kind: "talksDemands", nation: "" });
      }
      continue;
    }
    const points = pointsOn(now, nation);
    const ahead = points !== undefined && points.own > points.other;
    if (!old && ahead && !parties.some((one) => one.nation === own)) {
      events.push({ kind: "talksJoin", nation });
    }
  }
  for (const { nation, parties } of known.values()) {
    const kind = howItEnded(nation, parties, before, now);
    if (kind) {
      events.push({ kind, nation: nation === own ? "" : nation });
    }
  }
  return events;
}

/** Undefined if it was most likely the player's own doing. */
function howItEnded(
  nation: string,
  parties: PeaceConference["parties"],
  before: View,
  now: View,
): TalksAlertKind | undefined {
  const others = parties.filter((one) => one.nation !== now.nation);
  const fighting = others.some((one) =>
    atWar({ warfare: now.warfare, nation: one.nation }, nation),
  );
  if (nation === now.nation) {
    return fighting ? undefined : "talksPeace"; // The player has refused.
  }
  if (!atWar(now, nation)) {
    return fighting ? undefined : "talksPeace"; // The player has made a peace of their own.
  }
  if (others.length > 0 && !fighting) {
    return "talksMissed";
  }
  const [then, later] = [pointsOn(before, nation), pointsOn(now, nation)];
  return (later?.openTick ?? 0) > (then?.openTick ?? 0) ? "talksRefused" : "talksLapsed";
}
