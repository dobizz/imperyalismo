import { expect, test } from "vitest";
import type { Siege, View } from "../../net/view";
import { governedView, hexOf } from "../governance/testGovernance";
import { campaignsOf, describeCampaign, describeTrend, marksOf } from "./sieges";
import { blockade, occupation, siege } from "./testMilitary";

const names = { nation: (key: string) => key.toUpperCase(), province: (key: string) => key };
const about = (changes: Partial<View>) =>
  campaignsOf({ ...governedView(), tick: 100, ...changes }).map((one) => ({
    name: describeCampaign(one, names),
    trend: describeTrend(one),
    marks: marksOf([one]),
  }));

test("says how sieges stand and what comes of them", () => {
  expect(campaignsOf(governedView())).toEqual([]);
  const sieges = new Map<string, Siege>([
    ["1", siege({ province: "graz", besieger: "bavaria", progress: 300, pace: 200 })],
    ["2", siege({ province: "linz", besieger: "austria", progress: 60 })],
    ["3", { ...siege({ province: "tirol", besieger: "austria", progress: 60 }), fading: true }],
  ]);
  expect(about({ sieges })).toEqual([
    {
      name: "BAVARIA besieges graz.",
      trend: "50% done. The town falls in 30 s if nothing changes.",
      marks: [{ hex: hexOf("graz"), own: false, done: 0.5, text: "30 s" }],
    },
    {
      name: "You besiege linz.",
      trend: "10% done. The siege stands still.",
      marks: [{ hex: hexOf("linz"), own: true, done: 0.1, text: "10% holds" }],
    },
    // The player does not know where the town is.
    { name: "You besiege tirol.", trend: "10% done. The siege fades.", marks: [] },
  ]);
});

test("says when an occupied province changes hands", () => {
  const occupations = new Map([
    ["graz", occupation({ province: "graz", nation: "bavaria", transferTick: 1600 })],
    ["linz", occupation({ province: "linz", nation: "bavaria", occupying: true })],
  ]);
  expect(about({ occupations })).toEqual([
    {
      name: "BAVARIA occupies graz.",
      trend: "You lose the province in 5 min.",
      marks: [{ hex: hexOf("graz"), own: false, text: "5 min" }],
    },
    {
      name: "You occupy linz.",
      trend: "The province becomes yours in 0 s.",
      marks: [{ hex: hexOf("linz"), own: true, text: "0 s" }],
    },
  ]);
});

test("says which harbours are blockaded, and marks them unless more is going on there", () => {
  const blockades = [
    blockade("graz", "bavaria"),
    blockade("graz", "mali"),
    blockade("linz", "austria"),
  ];
  expect(about({ blockades })).toEqual([
    {
      name: "BAVARIA blockades the port of graz.",
      trend: "Nothing passes through the port: no goods, no supply and no repairs.",
      marks: [{ hex: hexOf("graz"), own: false, text: "Blockade" }],
    },
    expect.objectContaining({ name: "MALI blockades the port of graz." }),
    {
      name: "You blockade the harbour of linz.",
      trend: "If there is a port, nothing passes through it.",
      marks: [{ hex: hexOf("linz"), own: true, text: "Blockade" }],
    },
  ]);
  const sieges = new Map([["1", siege({ province: "linz", besieger: "austria" })]]);
  const marks = marksOf(campaignsOf({ ...governedView(), sieges, blockades }));
  expect(marks.map(({ text }) => text)).toEqual(["0% holds", "Blockade"]);
});
