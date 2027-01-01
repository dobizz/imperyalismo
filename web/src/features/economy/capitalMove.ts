import type { Orders } from "./useOrders";

/** What the player does with the move of the capital. */
export interface CapitalMove {
  /** The province of an order that the view does not show yet. */
  readonly ordering: string | undefined;
  /** Whether the view does not show yet that the move was cancelled. */
  readonly cancelling: boolean;
  readonly start: (province: string) => void;
  readonly cancel: () => void;
}

/** Moves the capital, with one order at a time. */
export function moveOfCapital({ pending, send }: Orders): CapitalMove {
  const ordering = pending("moveCapital")[0]?.province;
  const cancelling = pending("cancelCapitalMove").length > 0;
  const busy = ordering !== undefined || cancelling;
  return {
    ordering,
    cancelling,
    start: (province) => busy || send({ case: "moveCapital", value: { province } }),
    cancel: () => busy || send({ case: "cancelCapitalMove", value: {} }),
  };
}
