import { expect, test } from "vitest";
import {
  CommandResultCode,
  type SpyMission,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { newCatalogue } from "../economy/catalogue";
import { explainMission } from "../espionage/words";
import { newKnowledge } from "./catalogue";
import { formatMinutes, formatTicks } from "./time";
import { inTreeOrder, standing } from "./tree";
import {
  describeBranch,
  describeEffect,
  describeKnowledgeProblem,
  describeResearchWait,
} from "./words";

const catalogue = newCatalogue();

test("has words for effects and values that a newer server may send", () => {
  const say = (effect: Parameters<typeof describeEffect>[0]) => describeEffect(effect, catalogue);
  expect(say({ kind: "unlock_unit", unit: "war_elephants" })).toBe(
    "Lets you recruit war elephants.",
  );
  expect(say({ kind: "unlock_building", building: "powder_mill" })).toBe(
    "Lets you build: powder mill.",
  );
  expect(say({ kind: "unlock_unit" })).toBe("Lets you recruit .");
  expect(say({ kind: "unlock_building" })).toBe("Lets you build: .");
  expect(say({ kind: "output" })).toBe("Output of  +0%.");
  expect(say({ kind: "balance", number: "new" })).toBe("A number of your nation +0%.");
  expect(say({ kind: "balance" })).toBe("A number of your nation +0%.");
  expect(say({ kind: "unit", class: "navy" })).toBe("A value of navy units +0%.");
  expect(say({ kind: "other" })).toBe("Changes something in your nation.");
  expect(describeBranch("seafaring")).toBe("Seafaring");
  expect(describeBranch("alchemy")).toBe("Other");
});

test("says why research waits", () => {
  const say = (wait: WaitReason, year?: number) => describeResearchWait(wait, year, []);
  expect(say(WaitReason.TURN)).toContain("its turn");
  expect(say(WaitReason.YEAR)).toBe("Waits: its year has not come.");
  expect(say(WaitReason.PREREQUISITE)).toBe("Waits: it needs another technology first.");
  expect(say(WaitReason.RESOURCES)).toContain("not enough ducats or paper");
  expect(say(WaitReason.INSOLVENT)).toContain("insolvent");
  expect(say(99 as WaitReason)).toBe("Waits.");
});

test("has a sentence for every answer of the server", () => {
  const spy = { case: "recruitSpy", value: {} } as const;
  expect(describeKnowledgeProblem(spy, { status: "accepted", tick: 1 })).toBe("");
  expect(
    describeKnowledgeProblem(spy, {
      status: "rejected",
      code: CommandResultCode.INVALID_TARGET,
      tick: 1,
    }),
  ).toBe("The server refused the order.");
  expect(describeKnowledgeProblem(spy, { status: "unanswered" })).toContain("connection ended");
  expect(
    describeKnowledgeProblem(
      { case: undefined },
      {
        status: "rejected",
        code: CommandResultCode.NOT_ABLE,
        tick: 1,
      },
    ),
  ).toBe("The nation cannot do that now.");
});

test("puts prerequisites before what needs them, and names what it cannot find", () => {
  const info = (key: string, year: number, needs: string[] = []) => ({
    key,
    name: key,
    branch: "warfare",
    year,
    needs,
    effects: [],
    points: 1,
  });
  const techs = [info("b", 1500, ["a", "gone"]), info("a", 1600), info("c", 1500)];
  expect(inTreeOrder(new Map(techs.map((t) => [t.key, t]))).map((t) => t.key)).toEqual([
    "a",
    "b",
    "c",
  ]);
  const nothing = { known: new Set<string>(), queue: [], unknown: new Map(), needed: 1 };
  expect(standing(info("c", 1500), nothing, undefined)).toEqual({ state: "unsure" });
});

test("works out the year only with the calendar", () => {
  const knowledge = newKnowledge({ calendar: { first_year: 1500, year_ticks: { "7": 100 } } });
  expect(knowledge.year(250, 7)).toBe(1502);
  expect(knowledge.year(250, 14)).toBeUndefined();
  expect(newKnowledge().year(250, 7)).toBeUndefined();
  expect(newKnowledge().tech("seed_drill")).toBe("seed drill");
});

test("writes lengths of time", () => {
  expect([0, 59, 60, 125].map(formatMinutes)).toEqual(["0 min", "59 min", "1 h", "2 h 5 min"]);
});

test("writes how long ticks take, with seconds below an hour", () => {
  expect([-5, 0, 1, 299, 300, 1000, 17_999, 18_000, 18_001].map(formatTicks)).toEqual([
    ...["0 s", "0 s", "1 s", "1 min", "1 min", "3 min 20 s", "1 h", "1 h", "1 h 1 min"],
  ]);
});

test("says nothing about a mission that it does not know", () => {
  expect(explainMission(99 as SpyMission)).toBe("");
});
