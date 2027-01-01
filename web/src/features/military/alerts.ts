/**
 * What the player should hear of, found by comparing each view with the one before. It tells nothing that
 * the view does not. Everything here is pure, and its clock is the tick of the view.
 */
import { distance } from "../../game/path";
import { t } from "../../i18n";
import { SupplyStage, UnitEnd } from "../../net/gen/imperyalismo/v1/server_pb";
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
  | LossAlertKind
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

/** Losses of which the view says the reason. */
type LossAlertKind = "fallen" | "starved" | "sunk";

/** The ends of a unit that are news. One that the player has sent home is none. */
const ENDS: Partial<Record<UnitEnd, LossAlertKind>> = {
  [UnitEnd.FELL]: "fallen",
  [UnitEnd.STARVED]: "starved",
  [UnitEnd.WENT_DOWN]: "sunk",
};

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

const SMALL: ReadonlySet<AlertKind> = new Set<AlertKind>([
  ...(["attack", "losses", "fallen", "starved", "sunk", "message"] as const),
]);
const isSmall = ({ kind }: Event) => SMALL.has(kind);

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
      const end = now.lostUnits.get(id);
      // Without a reason, as after a new connection, only the player's own orders say that it was sent home.
      const kind = end === undefined ? !gone.has(id) && "losses" : ENDS[end];
      if (kind) {
        events.push({ kind, hex: hexOf(old), units: [id] });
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
  const count = units.length;
  switch (kind) {
    case "attack":
      return place
        ? t("military.yourUnitsAreUnderAttackNear", { count, place })
        : t("military.yourUnitsAreUnderAttack", { count });
    case "losses":
      return place
        ? t("military.youHaveLostUnitsNear", { count, place })
        : t("military.youHaveLostUnits", { count });
    case "fallen":
      return place
        ? t("military.yourUnitsFellNear", { count, place })
        : t("military.yourUnitsFell", { count });
    case "starved":
      return place
        ? t("military.yourUnitsStarvedNear", { count, place })
        : t("military.yourUnitsStarved", { count });
    case "sunk":
      return place
        ? t("military.yourUnitsWentDownNear", { count, place })
        : t("military.yourUnitsWentDown", { count });
    case "siege":
      return t("military.besieges", { who, place });
    case "blockade":
      return t("military.blockadesThePortOf", { who, place });
    case "cargoLost":
      return nation
        ? t("military.hasCapturedCargoOnItsWay", { nation: who })
        : t("military.anUnknownFleetHasCaptured");
    case "cargoCaptured":
      return t("military.yourShipsHaveCapturedCargo");
    case "townTaken":
      return t("military.theTownHasFallenToYou", { place });
    case "townLost":
      return t("military.theTownHasFallenTo", { place, who });
    case "townBack":
      return t("military.theTownIsYoursAgain", { place });
    case "townLeft":
      return t("military.youNoLongerHoldTheTown", { place });
    case "provinceGained":
      return t("military.belongsToYourNationNow", { place });
    case "provinceLost":
      return t("military.noLongerBelongsToYourNation", { place });
    case "notice":
      return t("military.hasGivenYouNoticeOfWar", { who });
    case "war":
      return t("military.hasDeclaredWarOnYou", { who });
    case "call":
      return t("military.callsYouToWar", { who });
    case "message":
      return t("military.hasWrittenToYou", { who });
    case "proposal":
      return t("military.hasSentYouAProposal", { who });
    case "counter":
      return t("military.hasAnsweredYourProposalWithOther", { who });
    case "accepted":
      return t("military.hasAcceptedYourProposal", { who });
    case "declined":
      return t("military.hasDeclinedYourProposal", { who });
    case "lapsed":
      return t("military.hasNotAnsweredYourProposalIn", { who });
    case "missed":
      return t("military.theProposalOfHasLapsed", { who });
    case "closed":
      return t("military.yourProposalToIsClosed", { who });
    case "broken":
      return t("military.hasBrokenATreatyWithYou", { who });
    case "talks":
      return t("military.yourEnemiesHaveOpenedAPeace");
    case "talksJoin":
      return t("military.aPeaceConferenceOnIsOpen", { who });
    case "talksDemands":
      return t("military.theDemandsOnYouInThe");
    case "talksPeace":
      return nation
        ? t("military.thePeaceConferenceOnHasEnded", { nation: who })
        : t("military.thePeaceConferenceOnYouHasEnded");
    case "talksMissed":
      return t("military.thePeaceConferenceOnHasEnded2", { who });
    case "talksRefused":
      return t("military.hasRefusedThePeaceConferenceThe", { who });
    case "talksLapsed":
      return t("military.thePeaceConferenceOnHasEnded3", { who });
    case "unpaid":
      return t("military.youCouldNotPayTheSubsidy", { who });
    case "minorJoined":
      return t("military.hasJoinedYourNation", { who });
    case "minorLost":
      return t("military.whichYouCourtedHasJoinedAnother", { who });
    case "sold":
      return t("military.yourGoodsWereSoldToAvert");
    case "lost":
      return t("military.hasLostTheGame", { who });
    case "lostToMinor":
      return t("military.hasLostTheGameItIs", { who });
    case "vote":
      return t("military.theCongressVotesOnAResolution", { who });
    case "accused":
      return t("military.theCongressVotesOnAResolution2");
    case "adopted":
      return t("military.theCongressHasAdoptedTheResolution", { who });
    case "adoptedAgainst":
      return t("military.theCongressHasAdoptedTheResolution2");
    case "rejected":
      return nation
        ? t("military.theCongressHasRejectedTheResolution", { nation: who })
        : t("military.theCongressHasRejectedAgainstYou");
    case "voteLapsed":
      return t("military.theVoteOfTheCongressHas");
    case "question":
      return t("military.anEventOfHistoryWaitsFor");
    case "embargoOver":
      return t("military.theEmbargoOfTheCongressOn");
    case "becameVassal":
      return t("military.yourNationIsTheVassalOf", { who });
    case "gotVassal":
      return t("military.isYourVassalNow", { who });
    case "freed":
      return t("military.youAreNoLongerTheVassal", { who });
    case "vassalLost":
      return t("military.isNoLongerYourVassal", { who });
    case "brokeAway":
      return t("military.hasBrokenAwayAndIsNo", { who });
    case "unprotected":
      return t("military.hasNotProtectedYouYouAre", { who });
    case "notProtected":
      return t("military.youHaveNotProtectedItIs", { who });
    case "ended":
      return t("military.yourNationHasBecomeAPart", { who });
    case "gained":
      return t("military.hasBecomeAPartOfYour", { who });
    case "annexed":
      return t("military.hasBecomeAPartOf", { who, overlord: nationName(overlord) });
  }
}
