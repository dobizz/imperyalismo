import { expect, test } from "vitest";
import shared from "./governanceCases.json";
import {
  estimate,
  hoursToRebellion,
  judge,
  newGovernanceData,
  type SentRules,
  totalLoad,
} from "./rules";

const rules: SentRules = shared.rules;

test.each(shared.cases)("estimates what the server reports: $name", (one) => {
  const result = estimate({
    rules,
    nationCulture: one.nation_culture,
    nation: one.before,
    own: one.own,
    candidate: one.candidate,
    population: one.population,
  });
  const told = (server: (typeof one)["before"]) => ({
    load: server.load,
    capacity: server.capacity,
    overextension: server.overextension,
    taxEfficiency: server.tax_efficiency,
    armyUpkeep: server.army_upkeep,
    unrestPerHour: server.unrest_per_hour,
  });
  expect(result.added).toEqual(one.added);
  expect(result.before).toEqual(told(one.before));
  expect(result.after).toEqual(told(one.after));
  expect(Object.fromEntries(result.loads)).toEqual(one.loads_after);
});

test("rounds down, and never takes more taxes than the least", () => {
  expect(judge(125, 100, rules)).toMatchObject({
    overextension: 25,
    taxEfficiency: 75,
    armyUpkeep: 112,
    unrestPerHour: 2,
  });
  expect(judge(151, 150, rules).overextension).toBe(0);
  expect(judge(1_000_000_000, 0, rules)).toMatchObject({
    overextension: 1_000_000,
    taxEfficiency: 20,
  });
});

test("counts the hours to a rebellion", () => {
  expect(hoursToRebellion(0, 3, rules)).toBe(34);
  expect(hoursToRebellion(94, 3, rules)).toBe(2);
  expect(hoursToRebellion(99, 9, rules)).toBe(1);
  expect(hoursToRebellion(100, 1, rules)).toBe(1);
});

test("adds up the parts of a load", () => {
  expect(totalLoad({ base: 10, population: 4, distance: 2, new: 10, culture: 5 })).toBe(31);
});

test("takes the public content from the catalogue, if the server sends it", () => {
  expect(newGovernanceData()).toBeUndefined();
  expect(newGovernanceData({})).toBeUndefined();
  const data = newGovernanceData({
    governance: rules,
    provinces: [{ key: "graz", culture: "austrian" }],
    nations: [{ key: "england", culture: "english" }],
  });
  expect(data?.provinceCulture("graz")).toBe("austrian");
  expect(data?.provinceCulture("vienna")).toBe("");
  expect(data?.nationCulture("england")).toBe("english");
  expect(data?.nationCulture("france")).toBe("");
  expect(newGovernanceData({ governance: rules })?.nationCulture("england")).toBe("");
});
