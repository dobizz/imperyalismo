import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { CommandOutcome, Intention, MatchStore } from "../../net/matchStore";
import { describeProblem } from "./words";

/** The intentions of the panels that use this. */
type OrderCase =
  | "queueBuilding"
  | "moveConstruction"
  | "cancelConstruction"
  | "trainWorkers"
  | "recruitUnit"
  | "moveRecruitment"
  | "cancelRecruitment"
  | "prospectProvince"
  | "cancelProspecting"
  | "moveCapital"
  | "cancelCapitalMove"
  | "postOffer"
  | "cancelOffer"
  | "setTariff"
  | "setEmbargo"
  | "queueResearch"
  | "moveResearch"
  | "cancelResearch"
  | "recruitSpy"
  | "sendSpy"
  | "recallSpy"
  | "dismissSpy"
  | "proposeTreaty"
  | "counterTreaty"
  | "acceptTreaty"
  | "closeTreatyProposal"
  | "breakTreaty"
  | "releaseVassal"
  | "resign"
  | "declareWar"
  | "answerCall"
  | "openConference"
  | "setDemands"
  | "answerConference"
  | "subsidizeMinorNation"
  | "proposeResolution"
  | "withdrawResolution"
  | "castVote"
  | "chooseEvent"
  | "setReserve"
  | "putRule"
  | "moveRule"
  | "removeRule";
type Order<Case extends OrderCase> = Extract<Intention, { case: Case }>["value"];

export interface Orders {
  /** The orders of a kind that the server has not answered. */
  readonly pending: <Case extends OrderCase>(kind: Case) => Order<Case>[];
  /** Sends an order, and says whether the server accepted it. `describe` puts a refusal into words. */
  readonly send: (intention: Intention, describe?: typeof describeProblem) => Promise<boolean>;
  /** Like `send`, but says all that the server answered. */
  readonly ask: (
    intention: Intention,
    describe?: typeof describeProblem,
  ) => Promise<CommandOutcome>;
  /** Why the last order did not work, or empty. */
  readonly problem: string;
  /** Forgets the problem, once the player has seen it. */
  readonly forget: () => void;
}

/**
 * Waits until the view shows what a command did that ran at a tick. The answer to a command comes before that view,
 * and may overtake others that are on their way. It also ends when no view will come any more.
 */
export function untilShown(store: MatchStore, ran: number): Promise<void> {
  // The answer to a command that was sent twice has no tick. The next view shows what it did.
  const tick = ran || (store.getState().view?.tick ?? 0) + 1;
  return new Promise((resolve) => {
    const look = () => {
      const { view, connection } = store.getState();
      if (!view || view.tick >= tick || connection.phase === "ended") {
        stop();
        resolve();
      }
    };
    const stop = store.subscribe(look);
    look();
  });
}

/** Gives orders to the server. What they change shows only once the server says so. */
export function useOrders(store: MatchStore): Orders {
  const commands = useSyncExternalStore(store.subscribe, () => store.getState().pending);
  const [problem, setProblem] = useState("");
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  async function ask(intention: Intention, describe = describeProblem) {
    setProblem("");
    const outcome = await store.send(intention);
    if (mounted.current) {
      setProblem(describe(intention, outcome));
    }
    return outcome;
  }
  return {
    pending: <Case extends OrderCase>(kind: Case) =>
      commands.flatMap(({ intention }) =>
        intention.case === kind ? [intention.value as Order<Case>] : [],
      ),
    problem,
    forget: () => setProblem(""),
    ask,
    send: async (intention, describe) => (await ask(intention, describe)).status === "accepted",
  };
}
