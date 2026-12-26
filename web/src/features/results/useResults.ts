import { useCallback, useEffect, useState } from "react";
import { request } from "../../net/api";
import { isRefusal } from "../lobby/lobby";
import { type Results, resultsApi } from "./results";

/** The server writes the results right after the end. If it has to restart in between, that takes some seconds more. */
const PAUSE = 1_000;
const ATTEMPTS = 30;

export interface Asked {
  readonly results?: Results;
  /** Why there are none, once the hook has stopped asking. */
  readonly error?: unknown;
}

/** Asks for the results of a match until there are some, but not forever. `again` starts over. */
export function useResults(id: string): Asked & { again: () => void } {
  const [asked, setAsked] = useState<Asked>({});
  const [round, setRound] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: another round asks again.
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number | undefined;
    const ask = async (left: number) => {
      try {
        const results = await request<Results>("GET", resultsApi(id), undefined, signal);
        if (!signal.aborted) {
          setAsked({ results });
        }
      } catch (error) {
        if (signal.aborted) {
          return;
        }
        if (left > 1 && (isRefusal(error, "no_results") || !isRefusal(error))) {
          timer = window.setTimeout(ask, PAUSE, left - 1);
        } else {
          setAsked({ error });
        }
      }
    };
    ask(ATTEMPTS);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [id, round]);
  const again = useCallback(() => {
    setAsked({});
    setRound((n) => n + 1);
  }, []);
  return { ...asked, again };
}
