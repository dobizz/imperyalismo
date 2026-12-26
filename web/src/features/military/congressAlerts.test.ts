import { expect, test } from "vitest";
import { ResolutionKind, ResolutionVerdict } from "../../net/gen/imperyalismo/v1/congress_pb";
import type { View } from "../../net/view";
import { diplomaticView, type Sent } from "../diplomacy/testDiplomacy";
import { describeAlert, NO_ALERTS, nextAlerts } from "./alerts";
import { congressEvents } from "./congressAlerts";

const { ADOPTED, REJECTED, LAPSED } = ResolutionVerdict;
const see = (congress: Sent["congress"]) => diplomaticView(congress ? { congress } : {});
const embargo = (nation: string, proposer = "japan") => ({
  ...{ kind: ResolutionKind.EMBARGO, proposer, nation },
});
const ended = (nation: string, verdict: ResolutionVerdict, tick = 9) => ({
  last: { resolution: embargo(nation), verdict, tick },
});
/** All that the player, Ming, is told. */
const news = (before: View, now: View) =>
  nextAlerts(NO_ALERTS, before, now, new Set()).list.map((alert) =>
    describeAlert(alert, "", (key) => key.toUpperCase()),
  );

test("tells that a vote begins, but not to who proposed it", () => {
  const before = see({ session: 1 });
  const vote = (nation: string, proposer?: string) =>
    see({ session: 1, motion: embargo(nation, proposer) });
  expect(news(before, vote("mali"))).toEqual([
    "The Congress votes on a resolution against MALI, and waits for your vote.",
  ]);
  expect(news(before, vote("ming"))).toEqual(["The Congress votes on a resolution against you."]);
  expect(news(before, vote("mali", "ming"))).toEqual([]);
  expect(news(vote("mali"), vote("mali"))).toEqual([]);
});

test("tells how a vote ended", () => {
  const before = see({ session: 1, motion: embargo("mali") });
  const says = (nation: string, verdict: ResolutionVerdict) =>
    news(before, see({ session: 2, ...ended(nation, verdict) }));
  expect(says("mali", ADOPTED)).toEqual(["The Congress has adopted the resolution against MALI."]);
  expect(says("ming", ADOPTED)).toEqual(["The Congress has adopted the resolution against you."]);
  expect(says("mali", REJECTED)).toEqual([
    "The Congress has rejected the resolution against MALI.",
  ]);
  expect(says("mali", LAPSED)).toEqual(["The vote of the Congress has ended without a result."]);
  const known = see(ended("mali", ADOPTED));
  expect(news(known, see({ session: 3, ...ended("mali", ADOPTED) }))).toEqual([]);
  expect(news(known, see(ended("mali", ADOPTED, 99)))).toHaveLength(1);
});

test("tells that an embargo on the player is over", () => {
  const on = (nation: string) => see({ inForce: embargo(nation) });
  expect(news(on("ming"), see({}))).toEqual(["The embargo of the Congress on you is over."]);
  expect(news(on("mali"), see({}))).toEqual([]);
  expect(news(on("ming"), see({ session: 2, inForce: embargo("ming") }))).toEqual([]);
});

test("tells nothing without a Congress or a change", () => {
  const one = see({ motion: embargo("mali") });
  expect(congressEvents(see(undefined), one)).toEqual([]);
  expect(congressEvents(one, see(undefined))).toEqual([]);
  expect(congressEvents(one, one)).toEqual([]);
});
