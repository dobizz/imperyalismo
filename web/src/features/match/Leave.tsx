import { useState } from "react";
import { navigate } from "../../app/usePath";
import type { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import { type Details, isRefusal, matchApi } from "../lobby/lobby";
import { useAction } from "../lobby/useAction";
import { Question } from "./Question";

const refusals = {
  match_closed: "You cannot leave now, because the match is just starting or is over.",
  eliminated: "Your nation has lost this match, so there is nothing to leave.",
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
      <button type="button" className="button quiet" onClick={() => setAsking(true)}>
        Leave match…
      </button>
      {asking && (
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
      title="Leave the match?"
      yes="Yes, leave"
      doing="Leaving…"
      onYes={leave}
    >
      <p>
        A computer player takes over {name} at once and plays on with everything it has. The match
        no longer counts towards the number of matches you can be in.
      </p>
      <p>If you resign instead, {name} loses and becomes a minor nation that no player leads.</p>
      <p className="blocked">
        You can never return to this match, and you will not see its results.
      </p>
    </Question>
  );
}
