import { expect, test } from "vitest";
import { DiplomaticCause } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Unit, View } from "../../net/view";
import { diplomaticView, OTHER, paper, type Sent } from "../diplomacy/testDiplomacy";
import { describeAlert, NO_ALERTS, nextAlerts } from "./alerts";
import { vassalEvents } from "./vassalAlerts";

const { CALL_REFUSED, TREATY_BROKEN } = DiplomaticCause;
const serves = (nation: string, overlord: string): Sent => ({
  vassalages: { vassals: [{ nation, overlord }] },
});
const annexed = (nation: string, by: string): Sent => ({
  vassalages: { annexed: [{ nation, by }] },
});
const blames = (cause: DiplomaticCause, own = false): Sent => ({
  relations: [
    { nation: "ming", reputationCauses: own ? [{ cause, points: -20 }] : [] },
    { nation: "mali", causes: [{ cause, points: -60 }] },
  ],
});
const relations: Sent = { relations: [{ nation: "ming" }, { nation: "mali" }] };
const see = (...changes: Sent[]) => diplomaticView(Object.assign({}, relations, ...changes));
/** All that the player is told. */
const news = (before: View, now: View) =>
  nextAlerts(NO_ALERTS, before, now, new Set()).list.map((alert) =>
    describeAlert(alert, "", (key) => key.toUpperCase()),
  );

test("tells of a new vassal or overlord, but not of those of others", () => {
  expect(news(see(), see(serves("ming", "mali")))).toEqual([
    "Your nation is the vassal of MALI now.",
  ]);
  expect(news(see(), see(serves("mali", "ming")))).toEqual(["MALI is your vassal now."]);
  expect(news(see(), see(serves("mali", "japan")))).toEqual([]);
  expect(news(see(serves("mali", "japan")), see())).toEqual([]);
  const same = see(serves("ming", "mali"));
  expect(vassalEvents(same, same)).toEqual([]);
  expect(vassalEvents(same, see(serves("ming", "mali")))).toEqual([]);
});

test("tells how a vassalage has ended, as far as the player can see", () => {
  const [ruling, serving] = [see(serves("mali", "ming")), see(serves("ming", "mali"))];
  expect(news(serving, see())).toEqual(["You are no longer the vassal of MALI."]);
  expect(news(serving, see(blames(CALL_REFUSED)))).toEqual([
    "MALI has not protected you. You are no longer its vassal.",
  ]);
  expect(news(ruling, see())).toEqual(["MALI is no longer your vassal."]);
  expect(news(ruling, see(blames(CALL_REFUSED, true)))).toEqual([
    "You have not protected MALI. It is no longer your vassal.",
  ]);
  // One line says it, and not a second one that a treaty was broken.
  expect(news(ruling, see(blames(TREATY_BROKEN)))).toEqual([
    "MALI has broken away and is no longer your vassal.",
  ]);
  expect(news(ruling, see(blames(TREATY_BROKEN, true)))).toEqual([
    "MALI is no longer your vassal.",
  ]);
  expect(news(ruling, see(serves("mali", "ming"), blames(TREATY_BROKEN)))).toEqual([
    "MALI has broken a treaty with you.",
  ]);
});

test("tells everybody of an annexation, once", () => {
  const term = { case: "annexation" as const, value: { vassal: OTHER } };
  const treaties = { treaties: { treaties: [paper([term], { proposed: true })] } };
  const before = see(serves("mali", "ming"), treaties);
  const now = see(annexed("mali", "ming"));
  expect(news(before, now)).toEqual(["MALI has become a part of your nation."]);
  expect(news(now, see(annexed("mali", "ming")))).toEqual([]);
  expect(news(before, see(serves("mali", "ming")))).toEqual(["MALI has declined your proposal."]);
  expect(news(see(serves("mali", "japan")), see(annexed("mali", "japan")))).toEqual([
    "MALI has become a part of JAPAN.",
  ]);
});

test("an annexed player hears only that, and not that all units are lost", () => {
  const unit = { id: 1n, owner: "ming", strength: 100 } as Unit;
  const before = { ...see(serves("ming", "mali")), units: new Map([[1n, unit]]) };
  expect(news(before, see(serves("ming", "mali")))).toEqual(["You have lost a unit."]);
  expect(news(before, see(annexed("ming", "mali")))).toEqual([
    "Your nation has become a part of MALI.",
  ]);
});
