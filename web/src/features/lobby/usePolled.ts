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
  // Each request has a number. An answer counts only if nothing newer has happened.
  const latest = useRef(0);

  const ask = useCallback(async () => {
    window.clearTimeout(timer.current);
    latest.current++;
    const mine = latest.current;
    let again = true;
    let change: (old: { data?: T }) => { data?: T; error?: unknown };
    try {
      const data = await request<T>("GET", path);
      change = () => ({ data });
    } catch (error) {
      again = !isRefusal(error);
      change = (old) => ({ data: old.data, error });
    }
    if (mine !== latest.current) {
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
      latest.current++;
    };
  }, [ask]);

  const update = useCallback(
    (data: T) => {
      window.clearTimeout(timer.current);
      latest.current++;
      setState({ data });
      timer.current = window.setTimeout(ask, pause);
    },
    [ask, pause],
  );
  return { ...state, update };
}
