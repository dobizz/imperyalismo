import { useRef, useSyncExternalStore } from "react";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { TICKS_PER_MINUTE } from "../technology/time";

export type Parts<Part extends keyof View> = Pick<View, Part> & { readonly minute: number };

/**
 * What a panel shows of the view, with the minute of the match. It stays the same object in most of the five views a
 * second. `parts` must not change.
 */
export function useParts<Part extends keyof View>(
  store: MatchStore,
  parts: readonly Part[],
): Parts<Part> | null {
  const last = useRef<View & { readonly minute: number }>(null);
  return useSyncExternalStore(store.subscribe, () => {
    const { view } = store.getState();
    const minute = Math.floor((view?.tick ?? 0) / TICKS_PER_MINUTE);
    const old = last.current;
    if (view && (minute !== old?.minute || parts.some((part) => view[part] !== old[part]))) {
      last.current = { ...view, minute };
    }
    return view && last.current;
  });
}
