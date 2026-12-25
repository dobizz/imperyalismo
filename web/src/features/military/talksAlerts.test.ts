import { expect, test } from "vitest";
import type { PeaceTalksSchema } from "../../net/gen/imperyalismo/v1/server_pb";
import { diplomaticView, type Plain } from "../diplomacy/testDiplomacy";
import { describeAlert, NO_ALERTS, nextAlerts } from "./alerts";

type Talks = Plain<typeof PeaceTalksSchema>;
type Conferences = NonNullable<Talks["conferences"]>;

/** Ming's view, with the wars that go on. */
const see = (wars: string[], conferences: Conferences = [], points: Talks["points"] = []) =>
  diplomaticView({
    warfare: {
      wars: wars.map((war) => {
        const [aggressor = "", defender = ""] = war.split(" ");
        return { aggressor, defender };
      }),
    },
    peaceTalks: { points, conferences },
  });
const news = (before: ReturnType<typeof see>, now: ReturnType<typeof see>) =>
  nextAlerts(NO_ALERTS, before, now, new Set()).list.map((alert) =>
    describeAlert(alert, "", (key) => key.toUpperCase()),
  );
const parties = (...nations: string[]) => nations.map((nation) => ({ nation }));

const attacked = ["mali ming", "japan ming"];
const on = (demands: Conferences[number]["parties"]) => [
  { nation: "ming", parties: demands ?? [] },
];

test("tells of a conference on the player, and of demands that change", () => {
  const before = see(attacked);
  const opened = see(attacked, on(parties("mali")));
  expect(news(before, opened)).toEqual(["Your enemies have opened a peace conference on you."]);
  expect(news(opened, { ...opened, tick: 301 })).toEqual([]);
  const more = see(attacked, on([{ nation: "mali", provinces: [{ province: "graz" }] }]));
  const changed = ["The demands on you in the peace conference have changed."];
  expect(news(opened, more)).toEqual(changed);
  const granted = { province: "graz", granted: true };
  expect(news(more, see(attacked, on([{ nation: "mali", provinces: [granted] }])))).toEqual([]);
  expect(news(more, see([], []))).toEqual(["The peace conference on you has ended with peace."]);
  expect(news(more, before)).toEqual([]); // The player refused.
  expect(news({ ...before, peaceTalks: null }, opened)).toHaveLength(1);
  expect(news(more, { ...see([]), peaceTalks: null })).toHaveLength(1);
});

test("tells of a conference that the player can join", () => {
  const wars = ["ming mali", "japan mali"];
  const [ahead, behind] = [[{ nation: "mali", own: 5 }], [{ nation: "mali", own: 5, other: 5 }]];
  const by = (...nations: string[]) => [{ nation: "mali", parties: parties(...nations) }];
  const before = see(wars, [], ahead);
  expect(news(before, see(wars, by("japan"), ahead))).toEqual([
    "A peace conference on MALI is open, and you can take part.",
  ]);
  expect(news(before, see(wars, by("japan"), behind))).toEqual([]);
  expect(news(before, see(wars, by("japan")))).toEqual([]);
  expect(news(before, see(wars, by("ming"), ahead))).toEqual([]);
  expect(news(see(wars, by("japan"), ahead), see(wars, by("japan"), behind))).toEqual([]);
});

test("tells how a conference on an enemy ended", () => {
  const wars = ["ming mali", "japan mali"];
  const at = (openTick: number) => [{ nation: "mali", own: 5, openTick }];
  const both = see(wars, [{ nation: "mali", parties: parties("japan", "ming") }], at(1));
  expect(news(both, see([]))).toEqual(["The peace conference on MALI has ended with peace."]);
  expect(news(both, see(["japan mali"]))).toEqual([]); // A peace of its own.
  expect(news(both, see(wars, [], at(900)))).toEqual([
    "MALI has refused the peace conference. The war goes on.",
  ]);
  const alone = see(wars, [{ nation: "mali", parties: parties("ming") }]);
  expect(news(alone, see(wars, []))).toEqual([
    "The peace conference on MALI has ended without a result.",
  ]);
  const others = see(wars, [{ nation: "mali", parties: parties("japan") }], at(1));
  expect(news(others, see(["ming mali"], [], at(1)))).toEqual([
    "The peace conference on MALI has ended with peace for those who took part. You are still at war.",
  ]);
});
