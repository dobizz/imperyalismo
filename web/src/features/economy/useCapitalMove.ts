import { useState } from "react";
import type { MatchStore } from "../../net/matchStore";
import { type Orders, untilShown } from "./useOrders";

/** What the player does with the move of the capital. */
export interface CapitalMove {
  /** The province of an order that the view does not show yet. */
  readonly ordering: string | undefined;
  /** Whether the view does not show yet that the move was cancelled. */
  readonly cancelling: boolean;
  readonly start: (province: string) => void;
  readonly cancel: () => void;
}

type Sent = Parameters<Orders["ask"]>[0] & { case: "moveCapital" | "cancelCapitalMove" };

/** Moves the capital, and remembers what was sent until the view shows what it did. */
export function useCapitalMove(store: MatchStore, orders: Orders): CapitalMove {
  const [sent, setSent] = useState<Sent>();
  async function send(intention: Sent) {
    if (sent) {
      return; // Once is enough.
    }
    setSent(intention);
    const outcome = await orders.ask(intention);
    if (outcome.status === "accepted") {
      await untilShown(store, outcome.tick);
    }
    setSent(undefined);
  }
  return {
    ordering: sent?.case === "moveCapital" ? sent.value.province : undefined,
    cancelling: sent?.case === "cancelCapitalMove",
    start: (province) => send({ case: "moveCapital", value: { province } }),
    cancel: () => send({ case: "cancelCapitalMove", value: {} }),
  };
}
