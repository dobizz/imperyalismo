/** Standing orders for tests, of the nation Ming. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  type OrdersPreview,
  OrdersPreviewSchema,
  PreviewResultCode,
  type RuleEffectSchema,
  RuleOutcome,
  type RulePreviewSchema,
  type StandingRuleSchema,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { diplomaticView, type Plain, type Sent } from "../diplomacy/testDiplomacy";

export type SentRule = Plain<typeof StandingRuleSchema>;
export type SentKind = NonNullable<SentRule["kind"]>;
export type SentEffect = NonNullable<MessageInitShape<typeof RuleEffectSchema>["effect"]>;

export const train: SentKind = {
  case: "trainWorkers",
  value: { province: "vienna", level: WorkerLevel.ARTISAN, count: 5 },
};
export const buy: SentKind = {
  case: "buy",
  value: { good: "grain", quantity: 200_000n, price: 5_000n, stock: 500_000n },
};

export const rule = (number: number, kind: SentKind, changes: SentRule = {}): SentRule => ({
  ...{ rule: number, on: true, kind },
  ...{ outcome: RuleOutcome.NOTHING_TO_DO, sinceTick: 300, ...changes },
});

/** The view of a nation with rules at a tick. */
export function ordersView(rules: SentRule[], changes: Sent = {}): View {
  return diplomaticView({ standingOrders: { rules }, ...changes });
}

export const effect = (value: SentEffect) => ({ effect: value });

export function answer(
  rules: Plain<typeof RulePreviewSchema>[],
  tick = 300,
  code = PreviewResultCode.DONE,
): OrdersPreview {
  return create(OrdersPreviewSchema, { code, tick, rules });
}
