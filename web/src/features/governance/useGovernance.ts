import { useEffect, useMemo, useState } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { useMapOverlay } from "../match/useMapOverlay";
import { candidateAt, type Measure, newHexLister, overlayAreas } from "./model";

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
  useOverlay(store, bridge, measure, chosen, () => show(undefined));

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
          setMissed(t("governance.chooseAProvinceOfOthersWhose"));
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

/** Colours the map by a measure, until another overlay takes its place. */
function useOverlay(
  store: MatchStore,
  bridge: EventBridge,
  measure: Measure | undefined,
  chosen: string,
  replaced: () => void,
) {
  const [list] = useState(newHexLister);
  const overlay = useMemo(
    () =>
      measure && {
        parts: (view: View | null) => [view?.hexes, view?.economy?.provinces],
        areas: (view: View | null) => overlayAreas(view, measure, chosen, list),
      },
    [measure, chosen, list],
  );
  useMapOverlay(store, bridge, overlay, replaced);
}
