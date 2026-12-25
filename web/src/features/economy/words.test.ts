import { expect, test } from "vitest";
import {
  BuildingLimit,
  CommandResultCode,
  Connection,
  FlowReason,
  HungerStage,
  SolvencyStage,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import { newCatalogue } from "./catalogue";
import { sentCatalogue } from "./testEconomy";
import {
  describeConnection,
  describeHunger,
  describeLimit,
  describeProblem,
  describeReason,
  describeStage,
  describeWait,
  describeWork,
  isCutOff,
  isHeldUp,
  isStuck,
} from "./words";

const catalogue = newCatalogue(sentCatalogue);
const NEWER = 99;
const values = (list: object) =>
  Object.values(list).filter((value): value is number => typeof value === "number");
const known = (list: object) => values(list).filter((value) => value !== 0);

test("every reason for a flow has a text of its own, and a newer one still shows", () => {
  const texts = known(FlowReason).map((reason) => describeReason(reason));
  expect(new Set(texts).size).toBe(texts.length);
  expect(texts).not.toContain("Other");
  expect(describeReason(NEWER as FlowReason)).toBe("Other");
});

test("every limit of a building is explained", () => {
  const texts = values(BuildingLimit).map((limit) =>
    describeLimit({ limit, lacking: "timber" }, catalogue),
  );
  expect(texts).toEqual([
    "Makes no goods.",
    "Works at full output.",
    "Held up: the province has too little labour left for it.",
    "Held up: there is too little timber.",
    "New. It starts work within a minute.",
    "Held up: not all of its goods can be carried to the capital.",
    "Stopped by sabotage. It works again after a while.",
  ]);
  expect(values(BuildingLimit).filter((limit) => isHeldUp({ limit }))).toEqual([2, 3, 5, 6]);
  expect(describeLimit({ limit: NEWER as BuildingLimit, lacking: "" }, catalogue)).toBe("Held up.");
  expect(isHeldUp({ limit: NEWER as BuildingLimit })).toBe(true);
});

test("every connection of a province is explained, and a newer one says nothing", () => {
  const texts = known(Connection).map((connection) => describeConnection(connection));
  expect(new Set(texts).size).toBe(5);
  expect(texts).not.toContain("");
  expect(describeConnection(NEWER as Connection)).toBe("");
  expect(known(Connection).filter(isCutOff)).toEqual([Connection.NO_LINK, Connection.BLOCKADED]);
});

test("every reason to wait is explained", () => {
  const missing = [
    { good: "", amount: 5_000n },
    { good: "timber", amount: 1_500n },
  ];
  const texts = values(WaitReason).map((wait) => describeWait(wait, missing, catalogue));
  expect(texts).toEqual([
    "Goes on.",
    "Waits for its turn.",
    "Waits: 5 ducats and 1.5 timber missing.",
    "Waits: the nation is insolvent.",
    "Waits: the people are hungry.",
    "Waits: there is nobody left to train.",
    "Waits: its year has not come.",
    "Waits: it needs another technology first.",
    "Waits: another nation occupies the province.",
  ]);
  expect(values(WaitReason).filter(isStuck)).toEqual([2, 3, 4, 5, 6, 7, 8]);
  expect(describeWait(NEWER as WaitReason, [], catalogue)).toBe("Waits.");
});

test("every stage has a text of its own", () => {
  for (const [stages, describe] of [
    [known(HungerStage), describeHunger],
    [known(SolvencyStage), describeStage],
  ] as [number[], (stage: number) => string][]) {
    const texts = stages.map(describe);
    expect(new Set(texts).size).toBe(4);
    expect(texts).not.toContain(describe(NEWER));
  }
});

const queue: Intention = { case: "queueBuilding", value: {} };
const rejected = (code: CommandResultCode): CommandOutcome => ({
  status: "rejected",
  code,
  tick: 1,
});

test.each<[string, Intention, CommandOutcome, RegExp]>([
  ["accepted", queue, { status: "accepted", tick: 1 }, /^$/],
  ["unanswered", queue, { status: "unanswered" }, /Check whether/],
  ["not sent", queue, { status: "not-sent", reason: "closed" }, /no connection/],
  ["too many", queue, { status: "not-sent", reason: "queue-full" }, /too many others/],
  ["no place", queue, rejected(CommandResultCode.INVALID_TARGET), /no place for it/],
  [
    "gone",
    { case: "cancelConstruction", value: {} },
    rejected(CommandResultCode.INVALID_TARGET),
    /Nothing was cancelled/,
  ],
  [
    "another kind",
    { case: "breakTreaty", value: {} },
    rejected(CommandResultCode.INVALID_TARGET),
    /^The server refused/,
  ],
  [
    "no kind",
    { case: undefined },
    rejected(CommandResultCode.INVALID_TARGET),
    /^The server refused/,
  ],
  ["too fast", queue, rejected(CommandResultCode.RATE_LIMITED), /too many came at once/],
  ["not able", queue, rejected(CommandResultCode.NOT_ABLE), /cannot do that now/],
  ["malformed", queue, rejected(CommandResultCode.MALFORMED), /^The server refused/],
])("explains an order that was %s", (_, intention, outcome, text) => {
  expect(describeProblem(intention, outcome)).toMatch(text);
});

test("says what a building can do, about one good if it extracts that", () => {
  const work = (key: string, good: string) =>
    describeWork(catalogue.info(key)?.work ?? [], good, catalogue);
  expect(work("sawmill", "")).toBe("At most 1 lumber a minute from 2 timber and 1 labour.");
  expect(work("crop_farm", "tea")).toBe("At most 2 tea a minute from 2 labour.");
});
