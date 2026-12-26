import { expect, test } from "vitest";
import { FlowReason } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { diplomaticView, paper, type Sent } from "../diplomacy/testDiplomacy";
import { economy } from "../economy/testEconomy";
import { describeAlert, NO_ALERTS, nextAlerts } from "./alerts";

const relations: Sent = { relations: [{ nation: "ming" }, { nation: "mali" }] };
const see = (changes: Sent = {}) => diplomaticView({ ...relations, ...changes });
const news = (before: View, now: View) =>
  nextAlerts(NO_ALERTS, before, now, new Set()).list.map((alert) =>
    describeAlert(alert, "", (key) => key.toUpperCase()),
  );
const eliminated = [{ nation: "mali", tick: 9 }];

test("tells of nations that lose the game, once", () => {
  const lost = see({ eliminated });
  expect(news(see(), lost)).toEqual(["MALI has lost the game."]);
  expect(news(lost, lost)).toEqual([]);
  expect(news(lost, { ...lost, eliminated: new Map(lost.eliminated) })).toEqual([]);
  expect(news(see(), see({ eliminated, minorNations: [{ nation: "mali" }] }))).toEqual([
    "MALI has lost the game. It is a minor nation now.",
  ]);
});

test("an annexation and proposals that end with a nation are no news of their own", () => {
  const vassalages = { annexed: [{ nation: "mali", by: "japan" }] };
  expect(news(see(), see({ eliminated, vassalages }))).toEqual([
    "MALI has become a part of JAPAN.",
  ]);
  const proposal = paper([{ case: "peace", value: {} }], { proposed: true });
  expect(news(see({ treaties: { treaties: [proposal] } }), see({ eliminated }))).toEqual([
    "MALI has lost the game.",
  ]);
});

test("tells when goods were sold to avert a bankruptcy", () => {
  const sale = [{ good: "", reason: FlowReason.LIQUIDATION, gained: 5_000n }];
  const [before, now] = [
    { ...see(), economy: economy() },
    { ...see(), economy: economy({ flows: sale }) },
  ];
  expect(news(before, now)).toEqual(["Your goods were sold to avert a bankruptcy."]);
  expect(news(now, now)).toEqual([]);
});
