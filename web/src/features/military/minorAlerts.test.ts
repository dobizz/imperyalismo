import { expect, test } from "vitest";
import { MinorFate } from "../../net/gen/imperyalismo/v1/server_pb";
import { diplomaticView, type Sent } from "../diplomacy/testDiplomacy";
import { describeAlert, dismiss, NO_ALERTS, nextAlerts } from "./alerts";
import { minorEvents } from "./minorAlerts";

type Minors = NonNullable<Sent["minorNations"]>;
const see = (...minorNations: Minors) => diplomaticView({ minorNations });
const none = new Set<bigint>();

test("tells what became of the minor nations that the player knows", () => {
  const before = see(
    ...["brunei", "hungary", "kilwa", "scotland"].map((nation) => ({ nation, subsidy: 50 })),
  );
  const after = see(
    { nation: "brunei", fate: MinorFate.JOINED_VIEWER },
    { nation: "hungary", fate: MinorFate.JOINED_OTHER, courted: true },
    { nation: "kilwa", fate: MinorFate.GONE },
    { nation: "scotland", unpaid: true },
    { nation: "just_met", fate: MinorFate.JOINED_OTHER, unpaid: true },
  );
  expect(minorEvents(before, after)).toEqual([
    { kind: "minorJoined", nation: "brunei" },
    { kind: "minorLost", nation: "hungary" },
    { kind: "unpaid", nation: "scotland" },
  ]);
  expect(minorEvents(after, after)).toEqual([]);
  expect(minorEvents(after, { ...after, minorNations: new Map(after.minorNations) })).toEqual([]);
  const { list } = nextAlerts(NO_ALERTS, before, after, none);
  expect(list.map((alert) => describeAlert(alert, "", (key) => key.toUpperCase()))).toEqual([
    "BRUNEI has joined your nation.",
    "HUNGARY, which you courted, has joined another nation.",
    "You could not pay the subsidy for SCOTLAND, so it has ended.",
  ]);
});

test("tells of every subsidy that ends, also after the player has dismissed the last", () => {
  const [paid, unpaid] = [
    see({ nation: "kilwa", subsidy: 50 }),
    see({ nation: "kilwa", unpaid: true }),
  ];
  const once = dismiss(nextAlerts(NO_ALERTS, paid, unpaid, none), 1);
  expect(nextAlerts(once, paid, unpaid, none).list.map(({ dismissed }) => dismissed)).toEqual([
    true,
    false,
  ]);
});
