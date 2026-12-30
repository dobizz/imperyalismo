/** Historical events for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  type HistoricalEventsSchema,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type View } from "../../net/view";
import type { SentCatalogue } from "../economy/catalogue";
import { sentCatalogue } from "../economy/testEconomy";

export const historyCatalogue: SentCatalogue = {
  ...sentCatalogue,
  units: [{ key: "pikemen", name: "Pikemen" }],
  calendar: { first_year: 1500, year_ticks: { "0": 43_200, "7": 10_080 } },
  events: [
    {
      key: "plague",
      name: "The plague",
      text: "Many died of the plague.",
      sources: ["A chronicle, p. 5", "A parish register"],
      explanation: "In the game nobody dies.",
      effects: [{ kind: "lose_good", nation: "mali", good: "grain", percent: 10 }],
      choices: [
        {
          key: "flee",
          name: "Flee",
          effects: [
            { kind: "relation", nation: "mali", other: "japan", points: -15 },
            { kind: "transfer_money", nation: "mali", other: "japan", amount: 50_000 },
            { kind: "units", nation: "mali", unit: "pikemen", province: "graz", count: 2 },
          ],
        },
        { key: "stay", name: "Stay", effects: [] },
      ],
    },
    {
      key: "embassy",
      name: "An embassy",
      text: "Envoys came from afar.",
      sources: ["Letters"],
      explanation: "",
      effects: [
        { kind: "relation", nation: "japan", other: "mali", points: 10 },
        { kind: "transfer_good", nation: "japan", other: "mali", good: "tea", amount: 5_000 },
      ],
      choices: [],
    },
  ],
};

export type SentEvents = MessageInitShape<typeof HistoricalEventsSchema>;

/** Mali is asked about the plague, 10 minutes before the deadline. */
export const asked = {
  questions: [
    {
      event: "plague",
      choices: ["flee", "stay"],
      defaultChoice: "stay",
      askedTick: 300,
      deadlineTick: 3_600,
    },
  ],
  happened: [{ event: "plague", tick: 300 }],
} satisfies SentEvents;

export const historyView = (historicalEvents?: SentEvents, tick = 600): View =>
  fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "mali",
      tick,
      ...(historicalEvents && { historicalEvents }),
    }),
  );
