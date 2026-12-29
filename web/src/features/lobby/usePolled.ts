import { useCallback, useEffect, useRef, useState } from "react";
import { request } from "../../net/api";
import { isRefusal } from "./lobby";

export interface Polled<T> {
  /** The newest answer. It stays when a later request fails. */
  data?: T;
  /** Why the last request failed, if it did. */
  error?: unknown;
  /** Takes a newer answer that came with a change, instead of waiting for the next request. */
  update: (data: T) => void;
}

/**
 * Asks for an address again and again, with a pause of so many milliseconds in between. It rests
 * while the tab is hidden, and after a refusal, which would only repeat. Give the component a new
 * key when the address changes.
 */
export function usePolled<T>(path: string, pause: number): Polled<T> {
  const [state, setState] = useState<{ data?: T; error?: unknown }>({});
  const timer = useRef<number>(undefined);
  // The request under way. It is cancelled when something newer happens or the component goes, so its
  // answer no longer counts. It could also be a refusal, if the player has just signed out.
  const current = useRef<AbortController>(undefined);

  const ask = useCallback(async () => {
    window.clearTimeout(timer.current);
    current.current?.abort();
    const mine = new AbortController();
    current.current = mine;
    let again = true;
    let change: (old: { data?: T }) => { data?: T; error?: unknown };
    try {
      const data = await request<T>("GET", path, undefined, mine.signal);
      change = () => ({ data });
    } catch (error) {
      again = !isRefusal(error);
      change = (old) => ({ data: old.data, error });
    }
    if (mine.signal.aborted) {
      return;
    }
    setState(change);
    if (again && !document.hidden) {
      timer.current = window.setTimeout(ask, pause);
    }
  }, [path, pause]);

  useEffect(() => {
    const onVisibility = () => {
      if (document.hidden) {
        window.clearTimeout(timer.current);
      } else {
        ask();
      }
    };
    ask();
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      window.clearTimeout(timer.current);
      current.current?.abort();
    };
  }, [ask]);

  const update = useCallback(
    (data: T) => {
      window.clearTimeout(timer.current);
      current.current?.abort();
      setState({ data });
      timer.current = window.setTimeout(ask, pause);
    },
    [ask, pause],
  );
  return { ...state, update };
}
