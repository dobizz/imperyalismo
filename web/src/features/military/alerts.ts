/**
 * What the player should hear of, found by comparing each view with the one before. It tells nothing that
 * the view does not. Everything here is pure, and its clock is the tick of the view.
 */
import { distance } from "../../game/path";
import { SupplyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Unit, View } from "../../net/view";
import { townsOf } from "../governance/model";
import { TICKS_PER_MINUTE } from "../technology/time";
import { atWar, hexOf } from "../units/orders";
import { type CongressAlertKind, congressEvents } from "./congressAlerts";
import { type FallAlertKind, fallEvents } from "./fallAlerts";
import { type FleetAlertKind, fleetEvents } from "./fleetAlerts";
import { type HistoryAlertKind, historyEvents } from "./historyAlerts";
import { type MinorAlertKind, minorEvents } from "./minorAlerts";
import { type TalksAlertKind, talksEvents } from "./talksAlerts";
import { isNewWar, type TreatyAlertKind, treatyEvents } from "./treatyAlerts";
import { type VassalAlertKind, vassalEvents } from "./vassalAlerts";

export type AlertKind =
  | "attack"
  | "losses"
  | "siege"
  | "townTaken"
  | "townLost"
  | "townBack"
  | "townLeft"
  | "provinceGained"
  | "provinceLost"
  | "notice"
  | "war"
  | "call"
  | "message"
  | TreatyAlertKind
  | TalksAlertKind
  | MinorAlertKind
  | VassalAlertKind
  | FallAlertKind
  | CongressAlertKind
  | FleetAlertKind
  | HistoryAlertKind;

interface Event {
  readonly kind: AlertKind;
  /** Where the map looks when the player clicks. Missing if there is no such place. */
  readonly hex?: number | undefined;
  /** The key of the province. */
  readonly province?: string;
  /** The key of the other nation, or empty if the player does not know it. */
  readonly nation?: string;
  /** The key of the overlord, in news of two other nations. */
  readonly overlord?: string;
  /** The player's own units that it is about. */
  readonly units: readonly bigint[];
}

export interface Alert extends Event {
  readonly id: number;
  /** The first tick at which it is gone. */
  readonly until: number;
  /** The player has seen it. It stays out of sight, and so does more of the same. */
  readonly dismissed: boolean;
}

export interface Alerts {
  /** Oldest first. */
  readonly list: readonly Alert[];
  /** The ID of the next one. */
  readonly next: number;
}

export const NO_ALERTS: Alerts = { list: [], next: 1 };

/** The most alerts at once. */
const MOST = 5;
/** Units that are hit no further apart than this are in one fight. */
const ONE_PLACE = 3;
/** A fight is over when nobody was hit for so long. Rounds are a few seconds apart. */
const FIGHT_LASTS = TICKS_PER_MINUTE / 2;
const LASTS = 2 * TICKS_PER_MINUTE;

const NOTHING: ReadonlySet<string> = new Set();

/**
 * The alerts after another view. `gone` are the units that the player disbands, whose loss is no news, and `closed`
 * the proposals that the player withdraws or declines, see treatyKey.
 */
export function nextAlerts(
  alerts: Alerts,
  before: View,
  now: View,
  gone: ReadonlySet<bigint>,
  closed: ReadonlySet<string> = NOTHING,
): Alerts {
  return withEvents(alerts, eventsOf(before, now, gone, closed), now.tick);
}

/** The alerts after nations have written to the player. */
export function messageAlerts(alerts: Alerts, senders: readonly string[], tick: number): Alerts {
  const events = senders.map((nation): Event => ({ kind: "message", nation, units: [] }));
  return withEvents(alerts, events, tick);
}

function withEvents(alerts: Alerts, events: readonly Event[], tick: number): Alerts {
  let { next } = alerts;
  let list = alerts.list.filter(({ until }) => until > tick);
  let changed = list.length < alerts.list.length;
  for (const event of events) {
    changed = true;
    const until = tick + (event.kind === "attack" ? FIGHT_LASTS : LASTS);
    const same = list.find((alert) => isSame(alert, event));
    if (same) {
      const units = [...new Set([...same.units, ...event.units])];
      list = list.map((alert) => (alert === same ? { ...alert, ...event, units, until } : alert));
    } else {
      list = [...list, { ...event, id: next++, until, dismissed: false }];
    }
  }
  while (list.length > MOST) {
    // What happens again and again goes first, then the oldest.
    const drop = list.find(({ dismissed }) => dismissed) ?? list.find(isSmall) ?? list[0];
    list = list.filter((alert) => alert !== drop);
  }
  return changed ? { list, next } : alerts;
}

const isSmall = ({ kind }: Event) => kind === "attack" || kind === "losses" || kind === "message";

export function dismiss(alerts: Alerts, id: number): Alerts {
  return {
    ...alerts,
    list: alerts.list.map((alert) => (alert.id === id ? { ...alert, dismissed: true } : alert)),
  };
}

/** What a nation does on purpose is news each time, also when the player has dismissed what it did before. */
const EACH_TIME: ReadonlySet<AlertKind> = new Set<AlertKind>([
  ...(["proposal", "counter", "accepted", "declined", "lapsed", "missed"] as const),
  ...(["closed", "broken", "call", "talks", "talksJoin", "talksDemands"] as const),
  ...(["talksPeace", "talksMissed", "talksRefused", "talksLapsed", "unpaid"] as const),
  ...(["becameVassal", "gotVassal", "freed", "vassalLost", "unprotected"] as const),
  ...(["brokeAway", "notProtected", "sold", "vote", "accused", "adopted"] as const),
  ...(["adoptedAgainst", "rejected", "voteLapsed", "embargoOver", "question"] as const),
]);

/** Whether something is more of what an alert says already. */
function isSame(alert: Alert, event: Event): boolean {
  return (
    !(alert.dismissed && EACH_TIME.has(event.kind)) &&
    alert.kind === event.kind &&
    alert.province === event.province &&
    alert.nation === event.nation &&
    (event.province !== undefined ||
      alert.hex === undefined ||
      event.hex === undefined ||
      distance(alert.hex, event.hex) <= ONE_PLACE)
  );
}

/** Everything that happened between two views. For `gone` and `closed` see nextAlerts. */
export function eventsOf(
  before: View,
  now: View,
  gone: ReadonlySet<bigint>,
  closed: ReadonlySet<string>,
): Event[] {
  const vassals = vassalEvents(before, now).map((event) => ({ ...event, units: [] }));
  if (now.annexed.has(now.nation)) {
    return vassals; // What the nation had is not lost in a fight, and one line says where it went.
  }
  return [
    ...unitEvents(before, now, gone),
    ...siegeEvents(before, now),
    ...townEvents(before, now),
    ...fleetEvents(before, now).map((event) => ({ ...event, units: [] })),
    ...provinceEvents(before, now),
    ...noticeEvents(before, now),
    ...warEvents(before, now),
    ...callEvents(before, now),
    ...talksEvents(before, now).map((event) => ({ ...event, units: [] })),
    ...minorEvents(before, now).map((event) => ({ ...event, units: [] })),
    ...treatyEvents(before, now, closed).map((event) => ({ ...event, units: [] })),
    ...vassals,
    ...fallEvents(before, now).map((event) => ({ ...event, units: [] })),
    ...congressEvents(before, now).map((event) => ({ ...event, units: [] })),
    ...historyEvents(before, now).map((event) => ({ ...event, units: [] })),
  ];
}

function unitEvents(before: View, now: View, gone: ReadonlySet<bigint>): Event[] {
  const events: Event[] = [];
  if (before.units === now.units) {
    return events;
  }
  for (const [id, old] of before.units) {
    const unit = now.units.get(id);
    if (old === unit || old.owner !== now.nation) {
      continue;
    }
    if (!unit) {
      if (!gone.has(id)) {
        events.push({ kind: "losses", hex: hexOf(old), units: [id] });
      }
    } else if ((unit.strength ?? 0) < (old.strength ?? 0) && wasHit(now, unit)) {
      events.push({ kind: "attack", hex: hexOf(unit), units: [id] });
    }
  }
  return events;
}

/** A starving unit loses strength by itself, so it was hit only if an enemy is next to it. */
function wasHit(view: View, unit: Unit): boolean {
  return (
    unit.supply !== SupplyStage.STARVING ||
    [...view.units.values()].some(
      (other) =>
        other.owner !== view.nation &&
        distance(hexOf(other), hexOf(unit)) <= 1 &&
        atWar(view, other.owner),
    )
  );
}

function siegeEvents(before: View, now: View): Event[] {
  const events: Event[] = [];
  for (const [key, { province, besieger }] of now.sieges) {
    if (besieger !== now.nation && !before.sieges.has(key)) {
      const hex = townsOf(now).get(province);
      events.push({ kind: "siege", hex, province, nation: besieger, units: [] });
    }
  }
  return events;
}

/** Towns that change hands, as far as the player's nation has a part in it. */
function townEvents(before: View, now: View): Event[] {
  const events: Event[] = [];
  if (before.occupations === now.occupations) {
    return events;
  }
  const towns = townsOf(now);
  const add = (kind: AlertKind, province: string, nation: string) =>
    events.push({ kind, hex: towns.get(province), province, nation, units: [] });
  for (const [province, { nation, occupying }] of now.occupations) {
    const old = before.occupations.get(province);
    if (old?.occupying !== occupying || old.nation !== nation) {
      add(occupying ? "townTaken" : "townLost", province, nation);
    }
  }
  for (const [province, { nation, occupying }] of before.occupations) {
    const ours = now.economy?.provinces.has(province) ?? false;
    // An occupation that ends with the transfer is an event of the province.
    if (!now.occupations.has(province) && ours !== occupying) {
      add(occupying ? "townLeft" : "townBack", province, nation);
    }
  }
  return events;
}

function provinceEvents(before: View, now: View): Event[] {
  const [had, has] = [before.economy?.provinces, now.economy?.provinces];
  if (!had || !has || had === has) {
    return [];
  }
  const towns = townsOf(now);
  const event = (kind: AlertKind, province: string): Event => ({
    ...{ kind, province, hex: towns.get(province), units: [] },
  });
  return [
    ...[...has.keys()].filter((key) => !had.has(key)).map((key) => event("provinceGained", key)),
    ...[...had.keys()].filter((key) => !has.has(key)).map((key) => event("provinceLost", key)),
  ];
}

/** The notices of war that others have given the player. */
function noticeEvents(before: View, now: View): Event[] {
  if (before.obligations === now.obligations) {
    return [];
  }
  const received = ({ obligations }: View) =>
    (obligations?.notices ?? []).filter(({ given }) => !given).map(({ nation }) => nation);
  const known = new Set(received(before));
  return received(now)
    .filter((nation) => !known.has(nation))
    .map((nation) => ({ kind: "notice", nation, units: [] }));
}

function warEvents(before: View, now: View): Event[] {
  if (before.warfare === now.warfare) {
    return [];
  }
  return (now.warfare?.wars ?? [])
    .filter(
      ({ aggressor, defender }) => defender === now.nation && isNewWar(before, now, aggressor),
    )
    .map(({ aggressor }) => ({ kind: "war", nation: aggressor, units: [] }));
}

/** The calls to arms that the player has received. */
function callEvents(before: View, now: View): Event[] {
  if (before.obligations === now.obligations) {
    return [];
  }
  const received = ({ obligations }: View) =>
    (obligations?.calls ?? []).filter((call) => call.received);
  const known = new Set(received(before).map(({ nation, enemy }) => `${nation} ${enemy}`));
  return received(now)
    .filter(({ nation, enemy }) => !known.has(`${nation} ${enemy}`))
    .map(({ nation }) => ({ kind: "call", nation, units: [] }));
}

/** An alert in one sentence. `place` is the name of the province where it happened. */
export function describeAlert(
  { kind, nation = "", overlord = "", units }: Alert,
  place: string,
  nationName: (key: string) => string,
): string {
  const who = nationName(nation);
  const near = place && ` near ${place}`;
  switch (kind) {
    case "attack":
      return units.length === 1
        ? `One of your units is under attack${near}.`
        : `${units.length} of your units are under attack${near}.`;
    case "losses":
      return units.length === 1
        ? `You have lost a unit${near}.`
        : `You have lost ${units.length} units${near}.`;
    case "siege":
      return `${who} besieges ${place}.`;
    case "blockade":
      return `${who} blockades the port of ${place}.`;
    case "cargoLost":
      return `${nation ? who : "An unknown fleet"} has captured cargo on its way to you.`;
    case "cargoCaptured":
      return "Your ships have captured cargo.";
    case "townTaken":
      return `${place}: the town has fallen to you.`;
    case "townLost":
      return `${place}: the town has fallen to ${who}.`;
    case "townBack":
      return `${place}: the town is yours again.`;
    case "townLeft":
      return `${place}: you no longer hold the town.`;
    case "provinceGained":
      return `${place} belongs to your nation now.`;
    case "provinceLost":
      return `${place} no longer belongs to your nation.`;
    case "notice":
      return `${who} has given you notice of war.`;
    case "war":
      return `${who} has declared war on you.`;
    case "call":
      return `${who} calls you to war.`;
    case "message":
      return `${who} has written to you.`;
    case "proposal":
      return `${who} has sent you a proposal.`;
    case "counter":
      return `${who} has answered your proposal with other terms.`;
    case "accepted":
      return `${who} has accepted your proposal.`;
    case "declined":
      return `${who} has declined your proposal.`;
    case "lapsed":
      return `${who} has not answered your proposal in time.`;
    case "missed":
      return `The proposal of ${who} has lapsed.`;
    case "closed":
      return `Your proposal to ${who} is closed.`;
    case "broken":
      return `${who} has broken a treaty with you.`;
    case "talks":
      return "Your enemies have opened a peace conference on you.";
    case "talksJoin":
      return `A peace conference on ${who} is open, and you can take part.`;
    case "talksDemands":
      return "The demands on you in the peace conference have changed.";
    case "talksPeace":
      return `The peace conference on ${nation ? who : "you"} has ended with peace.`;
    case "talksMissed":
      return `The peace conference on ${who} has ended with peace for those who took part. You are still at war.`;
    case "talksRefused":
      return `${who} has refused the peace conference. The war goes on.`;
    case "talksLapsed":
      return `The peace conference on ${who} has ended without a result.`;
    case "unpaid":
      return `You could not pay the subsidy for ${who}, so it has ended.`;
    case "minorJoined":
      return `${who} has joined your nation.`;
    case "minorLost":
      return `${who}, which you courted, has joined another nation.`;
    case "sold":
      return "Your goods were sold to avert a bankruptcy.";
    case "lost":
      return `${who} has lost the game.`;
    case "lostToMinor":
      return `${who} has lost the game. It is a minor nation now.`;
    case "vote":
      return `The Congress votes on a resolution against ${who}, and waits for your vote.`;
    case "accused":
      return "The Congress votes on a resolution against you.";
    case "adopted":
      return `The Congress has adopted the resolution against ${who}.`;
    case "adoptedAgainst":
      return "The Congress has adopted the resolution against you.";
    case "rejected":
      return `The Congress has rejected the resolution against ${nation ? who : "you"}.`;
    case "voteLapsed":
      return "The vote of the Congress has ended without a result.";
    case "question":
      return "An event of history waits for your decision. It is under History.";
    case "embargoOver":
      return "The embargo of the Congress on you is over.";
    case "becameVassal":
      return `Your nation is the vassal of ${who} now.`;
    case "gotVassal":
      return `${who} is your vassal now.`;
    case "freed":
      return `You are no longer the vassal of ${who}.`;
    case "vassalLost":
      return `${who} is no longer your vassal.`;
    case "brokeAway":
      return `${who} has broken away and is no longer your vassal.`;
    case "unprotected":
      return `${who} has not protected you. You are no longer its vassal.`;
    case "notProtected":
      return `You have not protected ${who}. It is no longer your vassal.`;
    case "ended":
      return `Your nation has become a part of ${who}.`;
    case "gained":
      return `${who} has become a part of your nation.`;
    case "annexed":
      return `${who} has become a part of ${nationName(overlord)}.`;
  }
}
