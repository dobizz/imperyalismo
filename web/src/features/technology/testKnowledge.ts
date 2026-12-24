/** Technologies, spies and a map for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  EspionageSchema,
  SpyMission,
  TechnologySchema,
  Terrain,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { type Espionage, fromSnapshot, type Technology, type View } from "../../net/view";
import type { SentCatalogue } from "../economy/catalogue";
import { sentCatalogue } from "../economy/testEconomy";

const tech = (key: string, branch: string, year: number, needs: string[] = [], effects = [{}]) => ({
  key,
  name: key.replace(/^\w/, (first) => first.toUpperCase()).replaceAll("_", " "),
  branch,
  year,
  needs,
  effects: effects as { kind: string }[],
  points: 30,
});

export const knowledgeCatalogue: SentCatalogue = {
  ...sentCatalogue,
  units: [{ key: "bombards", name: "Bombards" }],
  calendar: { first_year: 1500, year_ticks: { "0": 43_200, "7": 10_080 } },
  techs: [
    { ...tech("pottery", "industry", -16_300), effects: [] },
    tech("gunpowder", "warfare", 850, ["pottery"], [{ kind: "unlock_unit", unit: "bombards" }]),
    tech(
      "musket",
      "warfare",
      1500,
      ["gunpowder"],
      [{ kind: "unit", class: "infantry", stat: "strength", percent: 10 }],
    ),
    tech(
      "banking",
      "statecraft",
      1340,
      [],
      [{ kind: "balance", number: "tax_per_population", percent: 5 }],
    ),
    tech("steam", "industry", 1712, [], [{ kind: "output", good: "tea", percent: -5 }]),
  ],
};

type SentTechnology = MessageInitShape<typeof TechnologySchema>;
type SentEspionage = MessageInitShape<typeof EspionageSchema>;

export const unknown = (
  technology: string,
  changes: { discountPercent?: number; done?: number; money?: bigint; paper?: bigint } = {},
) => ({ technology, money: 100_800n, paper: 16_800n, ...changes });

/** The nation knows pottery and banking. */
export const sentTechnology: SentTechnology = {
  known: ["banking", "pottery"],
  needed: 204,
  unknown: [unknown("gunpowder"), unknown("musket"), unknown("steam")],
};

export const terms: SentEspionage["missions"] = [
  { mission: SpyMission.SCOUT, price: 50_000n, minutes: 30 },
  { mission: SpyMission.STEAL_TECHNOLOGY, price: 150_000n, minutes: 120 },
  { mission: SpyMission.SABOTAGE, price: 100_000n, minutes: 60 },
];

export const chances = [
  { mission: SpyMission.SCOUT, successPercent: 60, leastCapturePercent: 10 },
  { mission: SpyMission.STEAL_TECHNOLOGY, successPercent: 35, leastCapturePercent: 25 },
  { mission: SpyMission.SABOTAGE, successPercent: 45, leastCapturePercent: 20 },
];

export const sentEspionage: SentEspionage = {
  missions: terms,
  recruitPrice: 200_000n,
  mostSpies: 4,
  spies: [{ id: 1, skill: 1, chances }],
};

/** The player is Portugal. It sees Vienna, which Japan owns, and remembers Graz of Mali. */
const hexes = [
  { column: 0, row: 0, province: "lisbon", owner: "portugal", visible: true },
  { column: 1, row: 0, province: "vienna", owner: "japan", visible: true },
  { column: 2, row: 0, province: "vienna", owner: "mali", lastSeenTick: 5 },
  { column: 3, row: 0, province: "graz", owner: "japan", lastSeenTick: 3 },
  { column: 4, row: 0, province: "graz", owner: "mali", lastSeenTick: 9 },
  { column: 5, row: 0, province: "graz", owner: "japan", lastSeenTick: 4 },
  { column: 6, row: 0, province: "", owner: "", visible: true },
].map((hex) => ({ ...hex, terrain: [Terrain.PLAINS] }));

export function knowledgeView({
  tick = 0,
  technology = {},
  espionage = {},
}: {
  tick?: number;
  technology?: SentTechnology;
  espionage?: SentEspionage;
} = {}): View & { technology: Technology; espionage: Espionage } {
  const snapshot = create(ViewSnapshotSchema, {
    tick,
    nation: "portugal",
    hexes,
    technology: create(TechnologySchema, { ...sentTechnology, ...technology } as never),
    espionage: create(EspionageSchema, { ...sentEspionage, ...espionage } as never),
    market: { partners: [{ nation: "mali" }, { nation: "japan" }] },
  });
  return fromSnapshot(snapshot) as View & { technology: Technology; espionage: Espionage };
}
