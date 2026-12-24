/** A market for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  MarketSchema,
  OfferSide,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type Market } from "../../net/view";

const { SELL, BUY } = OfferSide;

/** Makes the market as it comes from the server. The player's nation trades with three others. */
export function market(changes: MessageInitShape<typeof MarketSchema> = {}): Market {
  const normal: MessageInitShape<typeof MarketSchema> = {
    offers: [
      { id: 1n, nation: "japan", side: SELL, good: "tea", quantity: 20_000n, price: 3_000n },
      { id: 2n, nation: "mali", side: SELL, good: "tea", quantity: 5_000n, price: 2_900n },
      { id: 3n, nation: "japan", side: BUY, good: "timber", quantity: 1_000n, price: 1_001n },
      { id: 4n, nation: "mali", side: BUY, good: "timber", quantity: 2_000n, price: 1_100n },
    ],
    ownOffers: [
      { id: 10n, side: SELL, good: "timber", quantity: 10_000n, price: 2_500n },
      { id: 11n, side: BUY, good: "tea", quantity: 4_000n, price: 2_000n, partners: ["mali"] },
    ],
    partners: [
      { nation: "japan", tariff: 5, tariffAbroad: 10 },
      { nation: "mali", tariff: 20, tariffAbroad: 25 },
      { nation: "ming", tariff: 10, tariffAbroad: 10, embargo: true },
    ],
  };
  const sent = create(MarketSchema, { ...normal, ...changes } as typeof normal);
  return fromSnapshot(create(ViewSnapshotSchema, { market: sent })).market as Market;
}
