import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { t } from "../../i18n";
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
      return t("diplomacy.thatWasTooFastWaitA");
    case ChatResultCode.INVALID_TEXT:
      return t("diplomacy.theMessageIsEmptyOrToo");
    case ChatResultCode.FORBIDDEN:
      return t("diplomacy.aModeratorHasMutedYouIn");
    case ChatResultCode.INVALID_NATION:
      return t("diplomacy.youCannotWriteToThisNation");
    case "not-sent":
      return t("diplomacy.thereIsNoConnectionNothingWas");
    case "unanswered":
      return t("diplomacy.theConnectionEndedBeforeTheAnswer");
    default:
      return t("diplomacy.theServerCouldNotDoThis");
  }
}
