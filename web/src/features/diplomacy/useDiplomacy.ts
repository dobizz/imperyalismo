import { useState } from "react";
import type { TreatyTerm } from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import { treatyKey } from "../military/treatyAlerts";
import { counterDraft, EMPTY_DRAFT, type TreatyDraft } from "./drafts";
import { useMessages } from "./useMessages";
import { describeDiplomacyProblem } from "./words";

export const PAGES = ["Nations", "Proposals", "Write a treaty", "Calls", "Messages"] as const;
export type Page = (typeof PAGES)[number];

/** Names a treaty or proposal of the player's nation: the other nation, and the number between the two. */
export interface TreatyKey {
  readonly nation: string;
  readonly number: number;
}

/** What the player does in diplomacy. It outlives the panel, so that closing that loses no draft. */
export function useDiplomacy(store: MatchStore) {
  const orders = useOrders(store);
  const [page, setPage] = useState<Page>("Nations");
  /** The nation that is shown in full, or empty. */
  const [nation, setNation] = useState("");
  const [draft, setDraft] = useState(EMPTY_DRAFT);
  /** The nation that the player is asked about before a declaration of war, or empty. */
  const [enemy, setEnemy] = useState("");
  const messages = useMessages(store);
  function send(intention: Parameters<typeof orders.send>[0]) {
    messages.forget();
    return orders.send(intention, describeDiplomacyProblem);
  }

  function write(next: TreatyDraft) {
    orders.forget();
    setDraft(next);
    setPage("Write a treaty");
  }

  /** Sends the draft, as a new proposal or as the answer to one. */
  async function propose(terms: TreatyTerm[]) {
    const { nation, answers: number } = draft;
    const accepted = await send(
      number === undefined
        ? { case: "proposeTreaty", value: { nation, terms } }
        : { case: "counterTreaty", value: { nation, number, terms } },
    );
    if (accepted) {
      setDraft((now) => (now === draft ? EMPTY_DRAFT : now));
      setPage((now) => (now === "Write a treaty" ? "Proposals" : now));
    }
  }

  const keysOf = (list: { nation?: string; number?: number }[]) =>
    list.map((one) => treatyKey(one as TreatyKey));
  const busy = new Set([
    ...keysOf(orders.pending("acceptTreaty")),
    ...keysOf(orders.pending("closeTreatyProposal")),
    ...keysOf(orders.pending("counterTreaty")),
    ...keysOf(orders.pending("breakTreaty")),
  ]);

  return {
    page,
    setPage,
    nation,
    setNation,
    draft,
    setDraft,
    /** Starts a proposal to a nation. A draft for the same nation stays. */
    start(nation: string) {
      write(
        draft.nation === nation && draft.answers === undefined ? draft : { ...EMPTY_DRAFT, nation },
      );
    },
    counter({ nation, number }: TreatyKey, terms: readonly TreatyTerm[]) {
      write(counterDraft(nation, number, terms));
    },
    propose,
    proposing: orders.pending("proposeTreaty").length + orders.pending("counterTreaty").length > 0,
    accept: ({ nation, number }: TreatyKey) =>
      send({ case: "acceptTreaty", value: { nation, number } }),
    closeProposal: ({ nation, number }: TreatyKey) =>
      send({ case: "closeTreatyProposal", value: { nation, number } }),
    breakTreaty: ({ nation, number }: TreatyKey) =>
      send({ case: "breakTreaty", value: { nation, number } }),
    /** Whether the server has not answered yet what the player did with a treaty. */
    isBusy: (key: TreatyKey) => busy.has(treatyKey(key)),
    answerCall: (caller: string, enemy: string, join: boolean) =>
      send({ case: "answerCall", value: { caller, enemy, join } }),
    answering: orders.pending("answerCall").map(({ caller, enemy }) => `${caller} ${enemy}`),
    enemy,
    askWar(nation: string) {
      orders.forget();
      setEnemy(nation);
    },
    async declareWar() {
      if (await send({ case: "declareWar", value: { nation: enemy } })) {
        setEnemy("");
      }
    },
    declaring: orders.pending("declareWar").length > 0,
    messages,
    /** Turns to the messages with a nation. */
    writeTo(nation: string) {
      messages.setWith(nation);
      setPage("Messages");
    },
    problem: messages.problem || orders.problem,
    forget() {
      messages.forget();
      orders.forget();
    },
  };
}

export type Diplomacy = ReturnType<typeof useDiplomacy>;
