import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { Intention, MatchStore } from "../../net/matchStore";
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
  /** The orders of a kind that the server has not answered, or that the view does not show yet. */
  readonly pending: <Case extends OrderCase>(kind: Case) => Order<Case>[];
  /** Sends an order, and says whether the server accepted it. `describe` puts a refusal into words. */
  readonly send: (intention: Intention, describe?: typeof describeProblem) => Promise<boolean>;
  /** Like `send`, but ends only once the view shows what the order did. For what would show the old state until then. */
  readonly sendAndSee: Orders["send"];
  /** Why the last order did not work, or empty. */
  readonly problem: string;
  /** Forgets the problem, once the player has seen it. */
  readonly forget: () => void;
}

/**
 * Waits until a command that was sent is not pending any more: the server has refused it, or the view shows what it did. It
 * also ends when no view will come any more.
 */
export function untilShown(store: MatchStore, sent: Intention): Promise<void> {
  return new Promise((resolve) => {
    const look = () => {
      if (!store.getState().pending.some(({ intention }) => intention === sent)) {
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
  async function send(intention: Intention, describe = describeProblem) {
    setProblem("");
    const outcome = await store.send(intention);
    if (mounted.current) {
      setProblem(describe(intention, outcome));
    }
    return outcome.status === "accepted";
  }
  return {
    pending: <Case extends OrderCase>(kind: Case) =>
      commands.flatMap(({ intention }) =>
        intention.case === kind ? [intention.value as Order<Case>] : [],
      ),
    problem,
    forget: () => setProblem(""),
    send,
    async sendAndSee(intention, describe) {
      const accepted = await send(intention, describe);
      await untilShown(store, intention);
      return accepted;
    },
  };
}
