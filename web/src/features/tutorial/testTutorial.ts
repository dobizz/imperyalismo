/** Views of a tutorial for tests, of the nation Ming, whose capital is Vienna. */
import { create, type Message, type MessageInitShape } from "@bufbuild/protobuf";
import {
  Connection,
  MarketSchema,
  StandingOrdersSchema,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type Unit, type View } from "../../net/view";
import { economy, province } from "../economy/testEconomy";

type SentProvince = ReturnType<typeof province>;
type SentEconomy = Exclude<Parameters<typeof economy>[0], Message | undefined>;

export interface Changes {
  provinces?: SentProvince[];
  economy?: SentEconomy;
  market?: MessageInitShape<typeof MarketSchema> | null;
  reserves?: { good: string; amount: bigint }[] | null;
  units?: Unit[];
  tick?: number;
}

export const capital = (changes: SentProvince = {}) =>
  province({ connection: Connection.CAPITAL, ...changes });
/** A province of the same nation, which comes first in every list. */
export const graz = (changes: SentProvince = {}) =>
  province({ province: "graz", connection: Connection.LAND, ...changes });

export function tutorialView(changes: Changes = {}): View {
  const { provinces = [graz(), capital()], market = {}, reserves = [], units = [] } = changes;
  const view = fromSnapshot(
    create(ViewSnapshotSchema, {
      ...{ tick: changes.tick ?? 10, nation: "ming" },
      ...(market && { market: create(MarketSchema, market) }),
      ...(reserves && { standingOrders: create(StandingOrdersSchema, { reserves }) }),
    }),
  );
  const sent: SentEconomy = {
    provinces,
    unitTerms: [
      { unit: "musketeers", locked: true },
      { unit: "archers", minutes: 15, strength: 10_000 },
    ],
    governance: { load: 79, capacity: 100, taxEfficiencyPercent: 100, armyUpkeepPercent: 100 },
  };
  return {
    ...view,
    economy: economy({ ...sent, ...changes.economy }),
    units: new Map(units.map((unit) => [unit.id, unit])),
  };
}
