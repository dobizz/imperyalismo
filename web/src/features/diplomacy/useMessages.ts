import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { ChatOutcome } from "../../net/chat";
import { ChatResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";

/** What the player reads and writes in the chat. It outlives the panel, like the draft of a treaty. */
export function useMessages(store: MatchStore) {
  const log = useSyncExternalStore(store.subscribe, () => store.getState().chat);
  /** The nation whose messages show, or empty for those to everyone. */
  const [partner, setWith] = useState("");
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  async function wait(asked: Promise<ChatOutcome>): Promise<boolean> {
    setProblem("");
    setBusy(true);
    const outcome = await asked;
    if (mounted.current) {
      setBusy(false);
      setProblem(describeChatProblem(outcome));
    }
    return outcome === ChatResultCode.DONE;
  }

  return {
    log,
    with: partner,
    setWith,
    text,
    setText,
    /** The server has not answered yet. */
    busy,
    async say() {
      if (await wait(store.say(partner, text))) {
        setText((now) => (now === text ? "" : now));
      }
    },
    mute: (muted: boolean) => wait(store.mute(partner, muted)),
    problem,
    forget: () => setProblem(""),
  };
}

/** Why something in the chat did not work, or empty. */
export function describeChatProblem(outcome: ChatOutcome): string {
  switch (outcome) {
    case ChatResultCode.DONE:
      return "";
    case ChatResultCode.RATE_LIMITED:
      return "That was too fast. Wait a few seconds and try again.";
    case ChatResultCode.INVALID_TEXT:
      return "The message is empty or too long. Characters that nobody can see are left out.";
    case ChatResultCode.FORBIDDEN:
      return "A moderator has muted you in the chat. The home page says why.";
    case ChatResultCode.INVALID_NATION:
      return "You cannot write to this nation.";
    case "not-sent":
      return "There is no connection. Nothing was sent.";
    case "unanswered":
      return "The connection ended before the answer. Look at the messages before you try again.";
    default:
      return "The server could not do this now. Try again.";
  }
}
