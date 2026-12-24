/** A view with towns and governance for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { sentHexes } from "../../game/testView";
import { TERRAINS } from "../../game/worldMap";
import {
  Connection,
  EconomySchema,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type View } from "../../net/view";
import type { SentCatalogue } from "../economy/catalogue";
import { province, sentCatalogue } from "../economy/testEconomy";

export const sentGovernance: SentCatalogue = {
  ...sentCatalogue,
  provinces: [
    { key: "graz", name: "Graz", culture: "austrian" },
    { key: "vienna", name: "Vienna", culture: "austrian" },
    { key: "linz", name: "Linz", culture: "austrian" },
    { key: "brno", name: "Brno", culture: "czech" },
  ],
  nations: [{ key: "austria", culture: "austrian" }],
  governance: {
    load_per_province: 10,
    load_per_population: 1,
    load_distance_hexes: 5,
    load_new_province: 10,
    load_foreign_culture: 5,
    capacity_per_governor_seat: 25,
    tax_efficiency_minimum_percent: 20,
    overextension_per_unrest: 10,
    overextension_per_upkeep_percent: 2,
    unrest_rebellion: 100,
    start_population_province: 4000,
  },
};

/** The town of each province, as column and row. */
export const TOWNS: Record<string, [column: number, row: number]> = {
  vienna: [10, 10],
  graz: [13, 10],
  linz: [20, 10],
  brno: [10, 20],
};

export const hexOf = (key: string) => {
  const [column, row] = TOWNS[key] as [number, number];
  return row * 360 + column;
};

type SentEconomy = MessageInitShape<typeof EconomySchema>;

/** Vienna is the capital and Graz connected to it. Linz and Brno belong to others. */
export function sentProvinces(): NonNullable<SentEconomy["provinces"]> {
  return [
    province({
      province: "vienna",
      connection: Connection.CAPITAL,
      loadBase: 10,
      loadPopulation: 8,
      unrest: 99,
      unrestPerHour: 0,
    }),
    province({
      province: "graz",
      connection: Connection.LAND,
      loadBase: 10,
      loadPopulation: 4,
    }),
  ];
}

export function governedView(
  economy: SentEconomy = {},
  { nation = "austria", towns = Object.keys(TOWNS) } = {},
): View {
  const owners: Record<string, string> = { vienna: nation, graz: nation, linz: "bavaria" };
  return fromSnapshot(
    create(ViewSnapshotSchema, {
      nation,
      // Each province is the hex of its town and the one east of it.
      hexes: sentHexes(({ column, row }) => {
        const key = Object.entries(TOWNS).find(
          ([, [c, r]]) => r === row && (c === column || c + 1 === column),
        )?.[0];
        return key
          ? {
              terrain: TERRAINS.indexOf("plains"),
              province: key,
              visible: true,
              owner: owners[key] ?? "",
            }
          : undefined;
      }),
      towns: towns.map((key) => {
        const [column, row] = TOWNS[key] as [number, number];
        return { column, row };
      }),
      economy: create(EconomySchema, {
        finances: { money: 1n },
        provinces: sentProvinces(),
        governance: {
          load: 32,
          capacity: 100,
          overextensionPercent: 0,
          taxEfficiencyPercent: 100,
          armyUpkeepPercent: 100,
        },
        ...economy,
      } as SentEconomy),
    }),
  );
}
