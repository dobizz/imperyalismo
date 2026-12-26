/** What the player should hear of blockades and raids, found by comparing two views. See alerts.ts. */
import type { View } from "../../net/view";
import { townsOf } from "../governance/model";

export type FleetAlertKind = "blockade" | "cargoLost" | "cargoCaptured";

export interface FleetEvent {
  readonly kind: FleetAlertKind;
  readonly province?: string;
  readonly hex?: number | undefined;
  /** The key of the other nation, or empty if the player did not see it. */
  readonly nation?: string;
}

export function fleetEvents(before: View, now: View): FleetEvent[] {
  return [...blockadeEvents(before, now), ...raidEvents(before, now)];
}

/** The blockades of the player's ports that are new. */
function blockadeEvents(before: View, now: View): FleetEvent[] {
  if (before.blockades === now.blockades) {
    return [];
  }
  const known = new Set(
    before.blockades.map(({ province, blockader }) => `${province} ${blockader}`),
  );
  return now.blockades
    .filter(({ province, blockader }) => {
      return blockader !== now.nation && !known.has(`${province} ${blockader}`);
    })
    .map(({ province, blockader }) => ({
      ...{ kind: "blockade", province, nation: blockader, hex: townsOf(now).get(province) },
    }));
}

/** The raids that are new. Their numbers only go up. */
function raidEvents(before: View, now: View): FleetEvent[] {
  const [old, raids] = [before.market?.raids, now.market?.raids];
  if (!old || !raids || old === raids) {
    return [];
  }
  const last = Math.max(0, ...old.keys());
  return [...raids.values()]
    .filter(({ number }) => number > last)
    .map(({ lost, raider }) =>
      lost ? { kind: "cargoLost", nation: raider } : { kind: "cargoCaptured" },
    );
}
