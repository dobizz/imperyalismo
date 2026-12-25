import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { PreviewResultCode, type RulePreview } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore, PreviewOutcome, PreviewRequest } from "../../net/matchStore";
import { describeNoPreview } from "./words";

/** How long the player must stop typing before the server is asked. */
export const TYPING_PAUSE = 600;
/** The server works out one preview a second for a player. */
export const BUSY_PAUSE = 1_100;
const MOST_TRIES = 4;

export interface Preview {
  /** What each rule would do, as the server said last. Empty before that. */
  readonly rules: readonly RulePreview[];
  /** The tick after which the server looked, if it did. */
  readonly tick: number | undefined;
  /** A new answer is on its way. */
  readonly working: boolean;
  /** Why there is no answer to the last question, or empty. */
  readonly problem: string;
  readonly again: () => void;
}

interface Answer {
  readonly question: string;
  readonly outcome: PreviewOutcome;
}

/**
 * Asks the server what the standing orders would do now. It asks again whenever `key` changes, which names what is
 * asked, and not while `request` is undefined.
 */
export function usePreview(
  store: MatchStore,
  request: PreviewRequest | undefined,
  key: string,
): Preview {
  const live = useSyncExternalStore(
    store.subscribe,
    () => store.getState().connection.phase === "live",
  );
  const [attempt, setAttempt] = useState(0);
  const [answer, setAnswer] = useState<Answer>();
  const [last, setLast] = useState<Extract<PreviewOutcome, object>>();
  const newest = useRef(request);
  newest.current = request;
  const pause = useRef(request ? 0 : TYPING_PAUSE); // A page that opens with a question has nobody typing.
  const question = `${attempt} ${key}`;
  const wanted = live && request !== undefined;
  useEffect(() => {
    if (!wanted) {
      return;
    }
    let current = true;
    const ask = async (tries: number) => {
      pause.current = TYPING_PAUSE;
      const outcome = await store.preview(newest.current as PreviewRequest);
      if (!current) {
        return;
      }
      const code = typeof outcome === "string" ? undefined : outcome.code;
      if (code === PreviewResultCode.BUSY && tries < MOST_TRIES) {
        timer = setTimeout(ask, BUSY_PAUSE, tries + 1);
        return;
      }
      setAnswer({ question, outcome });
      if (typeof outcome !== "string" && code === PreviewResultCode.DONE) {
        setLast(outcome);
      }
    };
    let timer = setTimeout(ask, pause.current, 1);
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [store, wanted, question]);
  const answered = answer?.question === question;
  return {
    rules: last?.rules ?? [],
    tick: last?.tick,
    working: wanted && !answered,
    problem: answered ? describeNoPreview(answer.outcome) : "",
    again: () => {
      pause.current = 0;
      setAttempt(attempt + 1);
    },
  };
}
