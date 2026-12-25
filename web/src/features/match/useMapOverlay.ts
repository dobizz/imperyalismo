import { useEffect, useRef } from "react";
import type { EventBridge } from "../../game/bridge";
import type { OverlayArea } from "../../game/overlayLooks";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { sameAreas } from "../governance/model";

/** What an overlay colours, and the parts of the view that this depends on. */
export interface MapOverlay {
  readonly parts: (view: View | null) => readonly unknown[];
  readonly areas: (view: View | null) => readonly OverlayArea[];
}

/**
 * Colours the map while there is an overlay, which must stay the same object as long as nothing about it
 * changes. The map shows one at a time: `replaced` is called when another one takes its place.
 */
export function useMapOverlay(
  store: MatchStore,
  bridge: EventBridge,
  overlay: MapOverlay | undefined,
  replaced: () => void,
) {
  const giveWay = useRef(replaced);
  giveWay.current = replaced;
  useEffect(() => {
    if (!overlay) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    let shown = true;
    bridge.emit("overlayTurn", overlay);
    bridge.on(
      "overlayTurn",
      () => {
        shown = false;
        giveWay.current();
      },
      signal,
    );
    let sent: readonly OverlayArea[] = [];
    let drawn: readonly unknown[] | undefined;
    const tell = () => {
      const { view } = store.getState();
      const parts = overlay.parts(view);
      // Most of the views of a second change none of them.
      if (!shown || parts.every((part, i) => drawn && part === drawn[i])) {
        return;
      }
      drawn = parts;
      const areas = overlay.areas(view);
      if (!sameAreas(areas, sent)) {
        sent = areas;
        bridge.emit("overlay", sent);
      }
    };
    tell();
    bridge.on("ready", () => bridge.emit("overlay", sent), signal);
    const unsubscribe = store.subscribe(tell);
    return () => {
      controller.abort();
      unsubscribe();
      if (shown) {
        bridge.emit("overlay", []);
      }
    };
  }, [store, bridge, overlay]);
}
