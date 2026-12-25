import { expect, test } from "vitest";
import type { Siege, View } from "../../net/view";
import { governedView, hexOf } from "../governance/testGovernance";
import { campaignsOf, describeCampaign, describeTrend, marksOf } from "./sieges";
import { occupation, siege } from "./testMilitary";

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
