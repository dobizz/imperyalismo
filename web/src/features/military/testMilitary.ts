/** Sieges, occupations, blockades and the data about units for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  BlockadeSchema,
  OccupationSchema,
  SiegeSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { SentCatalogue } from "../economy/catalogue";
import { sentCatalogue } from "../economy/testEconomy";

export const siege = (changes: MessageInitShape<typeof SiegeSchema>) =>
  create(SiegeSchema, { needed: 600, ...changes });

export const occupation = (changes: MessageInitShape<typeof OccupationSchema>) =>
  create(OccupationSchema, changes);

export const blockade = (province: string, blockader: string) =>
  create(BlockadeSchema, { province, blockader });

export const sentMilitary: SentCatalogue = {
  ...sentCatalogue,
  goods: [...sentCatalogue.goods, { key: "gunpowder", name: "Gunpowder" }],
  units: [
    { key: "settlers", name: "Settlers" },
    {
      ...{ key: "archers", name: "Archers", class: "ranged", upkeep: 500, food: 1_000 },
      ...{ supplies: [], requires: [] },
    },
    {
      ...{ key: "arquebusiers", name: "Arquebusiers", class: "ranged", upkeep: 900, food: 1_000 },
      ...{ supplies: [{ good: "gunpowder", amount: 50 }], requires: ["matchlock"] },
    },
    { key: "junks", name: "Junks", class: "navy", upkeep: 2_000, food: 1_000 },
    { key: "carracks", name: "Carracks", class: "transport", upkeep: 2_000, food: 1_000 },
  ],
  techs: [],
  carries: { carracks: 2 },
  movement: {
    land_costs: [0, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 0, 0],
    sea_costs: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 100, 100],
    ships: ["junks", "carracks"],
    units_per_order: 2,
    waypoints_per_order: 3,
  },
  war: {
    relation: -80,
    relation_no_cause: -100,
    reputation_no_cause: -15,
    unrest_no_cause: 10,
    relation_treaty_broken: -60,
    reputation_treaty_broken: -20,
  },
};
