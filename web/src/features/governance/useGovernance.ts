import { useEffect, useState } from "react";
import type { EventBridge } from "../../game/bridge";
import type { OverlayArea } from "../../game/overlayLooks";
import type { MatchStore } from "../../net/matchStore";
import { candidateAt, type Measure, newHexLister, overlayAreas, sameAreas } from "./model";

/** What stays while the panel is closed: the overlay of the map, and the province chosen for adding. */
export interface Governance {
  /** What the map is coloured by, or nothing if it is not. */
  readonly measure: Measure | undefined;
  readonly show: (measure: Measure | undefined) => void;
  /** The key of the province chosen for adding, or empty. */
  readonly chosen: string;
  readonly choose: (province: string) => void;
  /** The player is choosing a province on the map. */
  readonly picking: boolean;
  readonly pick: () => void;
  readonly stopPicking: () => void;
  /** Why the last click on the map chose nothing, or empty. */
  readonly missed: string;
}

export function useGovernance(
  store: MatchStore,
  bridge: EventBridge,
  /** Called once a province is chosen on the map. */
  picked: () => void,
): Governance {
  const [measure, show] = useState<Measure>();
  const [chosen, choose] = useState("");
  const [picking, setPicking] = useState(false);
  const [missed, setMissed] = useState("");
  useOverlay(store, bridge, measure, chosen);

  useEffect(() => {
    if (!picking) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    bridge.emit("picking", true);
    bridge.on(
      "hexClicked",
      ({ hex, second }) => {
        const view = store.getState().view;
        if (second || !view) {
          return; // The right button still gives orders.
        }
        const province = candidateAt(view, hex);
        if (province) {
          choose(province);
          setPicking(false);
          picked();
        } else {
          setMissed("Choose a province of others whose town you know.");
        }
      },
      signal,
    );
    window.addEventListener("keydown", (event) => event.key === "Escape" && setPicking(false), {
      signal,
    });
    return () => {
      controller.abort();
      bridge.emit("picking", false);
    };
  }, [picking, store, bridge, picked]);

  return {
    measure,
    show,
    chosen,
    choose,
    picking,
    pick: () => {
      setMissed("");
      setPicking(true);
    },
    stopPicking: () => setPicking(false),
    missed,
  };
}

/** Tells the map what to colour, when that changes and when a map has just loaded. */
function useOverlay(
  store: MatchStore,
  bridge: EventBridge,
  measure: Measure | undefined,
  chosen: string,
) {
  const [list] = useState(newHexLister);
  useEffect(() => {
    if (!measure) {
      return;
    }
    const controller = new AbortController();
    let sent: readonly OverlayArea[] = [];
    let drawn: readonly unknown[] = [];
    const tell = () => {
      const { view } = store.getState();
      // Most of the views of a second change neither.
      if (view?.hexes === drawn[0] && view?.economy?.provinces === drawn[1]) {
        return;
      }
      drawn = [view?.hexes, view?.economy?.provinces];
      const areas = overlayAreas(view, measure, chosen, list);
      if (!sameAreas(areas, sent)) {
        sent = areas;
        bridge.emit("overlay", sent);
      }
    };
    tell();
    bridge.on("ready", () => bridge.emit("overlay", sent), controller.signal);
    const unsubscribe = store.subscribe(tell);
    return () => {
      controller.abort();
      unsubscribe();
      bridge.emit("overlay", []);
    };
  }, [store, bridge, measure, chosen, list]);
}
