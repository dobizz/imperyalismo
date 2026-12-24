import { useEffect, useState } from "react";
import type { Movement } from "../../game/selection";
import { request } from "../../net/api";

/** The part of `GET /api/catalogue` about movement. */
export interface SentMovement {
  land_costs: number[];
  sea_costs: number[];
  ships: string[];
  units_per_order: number;
}

/**
 * Loads the costs of movement once they are `wanted`, which is when a unit is selected. Undefined until
 * then, and if that fails there is no preview.
 */
export function useMovement(wanted: boolean): Movement | undefined {
  const [movement, setMovement] = useState<Movement>();
  const load = wanted && !movement;
  useEffect(() => {
    if (!load) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    request<{ movement?: SentMovement } | undefined>(
      "GET",
      "/api/catalogue",
      undefined,
      signal,
    ).then(
      (sent) => {
        const movement = sent?.movement; // A server that is older than the client sends none.
        if (movement) {
          setMovement({
            landCosts: movement.land_costs,
            seaCosts: movement.sea_costs,
            ships: new Set(movement.ships),
            unitsPerOrder: movement.units_per_order,
          });
        }
      },
      (error: unknown) => {
        if (!signal.aborted) {
          console.error("The costs of movement could not be loaded.", error);
        }
      },
    );
    return () => controller.abort();
  }, [load]);
  return movement;
}
