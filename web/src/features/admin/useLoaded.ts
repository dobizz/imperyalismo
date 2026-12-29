import { useCallback, useEffect, useRef, useState } from "react";
import { request } from "../../net/api";

/**
 * Asks for an address once, and again on `reload`. It never asks on its own, because the server writes down
 * what a moderator looks at. The last answer stays until there is a newer one.
 */
export function useLoaded<T>(path: string): {
  data?: T;
  /** Why the last request failed, if it did. */
  error?: unknown;
  reload: () => Promise<void>;
} {
  const [state, setState] = useState<{ data?: T; error?: unknown }>({});
  const current = useRef<AbortController>(undefined);
  const reload = useCallback(async () => {
    current.current?.abort();
    const mine = new AbortController();
    current.current = mine;
    let change: (old: { data?: T }) => { data?: T; error?: unknown };
    try {
      const data = await request<T>("GET", path, undefined, mine.signal);
      change = () => ({ data });
    } catch (error) {
      change = (old) => ({ data: old.data, error });
    }
    if (!mine.signal.aborted) {
      setState(change);
    }
  }, [path]);
  useEffect(() => {
    reload();
    return () => current.current?.abort();
  }, [reload]);
  return { ...state, reload };
}
