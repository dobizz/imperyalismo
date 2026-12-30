import { useState } from "react";
import { navigate } from "../../app/usePath";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import { request } from "../../net/api";
import { type Details, isRefusal, matchApi } from "../lobby/lobby";
import { useAction } from "../lobby/useAction";
import { endTutorial } from "../tutorial/match";
import { LEAVE } from "../tutorial/words";
import { Question } from "./Question";

const refusals = {
  match_closed: t("match.youCannotLeaveNowBecauseThe"),
  eliminated: t("match.yourNationHasLostThisMatch"),
};

/** A button to leave a match that goes on, which asks first. */
export function Leave({
  match,
  bridge,
  nationName,
}: {
  match: Details | undefined;
  bridge: EventBridge;
  nationName: (key: string) => string;
}) {
  const [asking, setAsking] = useState(false);
  const own = match?.seats.find((seat) => seat.you);
  const canLeave = match?.status === "running" || match?.status === "paused";
  if (!canLeave || !own?.nation || own.eliminated) {
    return null;
  }
  return (
    <>
      <button
        type="button"
        className="button quiet"
        aria-haspopup="dialog"
        onClick={() => setAsking(true)}
      >
        {match.tutorial ? t("tutorial.endTheTutorialAsk") : t("match.leaveMatch")}
      </button>
      {asking && match.tutorial && (
        <SureOfTutorial {...{ bridge }} id={match.id} close={() => setAsking(false)} />
      )}
      {asking && !match.tutorial && (
        <Sure
          {...{ bridge }}
          id={match.id}
          name={nationName(own.nation)}
          close={() => setAsking(false)}
        />
      )}
    </>
  );
}

/** The match ends with the player, so nobody takes over, and nothing is lost for good. */
function SureOfTutorial(props: { id: string; bridge: EventBridge; close: () => void }) {
  const { id, bridge, close } = props;
  const { busy, problem, run } = useAction();
  const end = () =>
    run(async () => {
      await endTutorial(id);
      navigate("/");
    });
  return (
    <Question
      {...{ busy, problem, bridge, close }}
      title={LEAVE.title}
      yes={t("match.yesEndIt")}
      doing={t("match.ending")}
      onYes={end}
    >
      <p>{LEAVE.text}</p>
    </Question>
  );
}

function Sure(props: { id: string; name: string; bridge: EventBridge; close: () => void }) {
  const { id, name, bridge, close } = props;
  const { busy, problem, run } = useAction(refusals);
  const leave = () =>
    run(async () => {
      try {
        await request("DELETE", `${matchApi(id)}/seat`);
      } catch (error) {
        // The player has left before, perhaps in another tab.
        if (!isRefusal(error, "not_found")) {
          throw error;
        }
      }
      navigate("/");
    });
  return (
    <Question
      {...{ busy, problem, bridge, close }}
      title={t("match.leaveTheMatch")}
      yes={t("match.yesLeave")}
      doing={t("match.leaving")}
      onYes={leave}
    >
      <p>{t("match.aComputerPlayerTakesOverAt", { name })}</p>
      <p>{t("match.ifYouResignInsteadLosesAnd", { name })}</p>
      <p className="blocked">{t("match.youCanNeverReturnToThis")}</p>
    </Question>
  );
}
