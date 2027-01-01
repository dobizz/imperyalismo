import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import { type TreatyTerm, TreatyTermSchema } from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { Intention, MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import { treatyKey } from "../military/treatyAlerts";
import type { PageOf } from "../panel/panels";
import { counterDraft, EMPTY_DRAFT, type TreatyDraft } from "./drafts";
import { useMessages } from "./useMessages";
import { describeDiplomacyProblem } from "./words";

/** The demands that the player writes for a peace conference. The most important province is the first. */
export interface DemandsDraft {
  /** The nation that the conference is on. */
  readonly nation: string;
  readonly provinces: readonly string[];
  /** Ducats as typed. */
  readonly money: string;
}

/** The resolution that the player writes for the next Congress. */
export interface ResolutionDraft {
  readonly kind: ResolutionKind;
  /** The nation that it is about, or the province of a claim. Empty until the player has chosen. */
  readonly nation: string;
  readonly province: string;
}

const NO_RESOLUTION: ResolutionDraft = { kind: ResolutionKind.EMBARGO, nation: "", province: "" };

const PEACE = create(TreatyTermSchema, { term: { case: "peace", value: {} } });

/** Names a treaty or proposal of the player's nation: the other nation, and the number between the two. */
export interface TreatyKey {
  readonly nation: string;
  readonly number: number;
}

/** What the player does in diplomacy. It outlives the panel, so that closing that loses no draft. */
export function useDiplomacy(store: MatchStore) {
  const orders = useOrders(store);
  const [page, setPage] = useState<PageOf<"diplomacy">>("nations");
  /** The nation that is shown in full, or empty. */
  const [nation, setNation] = useState("");
  const [draft, setDraft] = useState(EMPTY_DRAFT);
  /** The nation that the player is asked about before a declaration of war, or empty. */
  const [enemy, setEnemy] = useState("");
  /** Undefined while the player has changed nothing. */
  const [demands, setDemands] = useState<DemandsDraft>();
  const [resolution, setResolution] = useState(NO_RESOLUTION);
  const messages = useMessages(store);
  function send(intention: Intention) {
    messages.forget();
    return orders.send(intention, describeDiplomacyProblem);
  }
  /** Like `send`, but ends only once the view shows what the order did. */
  function sendAndSee(intention: Intention) {
    messages.forget();
    return orders.sendAndSee(intention, describeDiplomacyProblem);
  }

  function write(next: TreatyDraft) {
    orders.forget();
    setDraft(next);
    setPage("writeATreaty");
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
      setPage((now) => (now === "writeATreaty" ? "proposals" : now));
    }
  }

  const proposedTo = [...orders.pending("proposeTreaty"), ...orders.pending("counterTreaty")].map(
    ({ nation = "" }) => nation,
  );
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
    /** The nations to which a proposal is on its way, which the view does not show yet. */
    proposedTo,
    proposing: proposedTo.length > 0,
    accept: ({ nation, number }: TreatyKey) =>
      send({ case: "acceptTreaty", value: { nation, number } }),
    closeProposal: ({ nation, number }: TreatyKey) =>
      send({ case: "closeTreatyProposal", value: { nation, number } }),
    breakTreaty: ({ nation, number }: TreatyKey) =>
      send({ case: "breakTreaty", value: { nation, number } }),
    /** Lets a vassal go. */
    release: (nation: string) => send({ case: "releaseVassal", value: { nation } }),
    releasing: orders.pending("releaseVassal").length > 0,
    /** Whether the view does not show yet what the player did with a treaty. */
    isBusy: (key: TreatyKey) => busy.has(treatyKey(key)),
    answerCall: (caller: string, enemy: string, join: boolean) =>
      send({ case: "answerCall", value: { caller, enemy, join } }),
    answering: orders.pending("answerCall").map(({ caller, enemy }) => `${caller} ${enemy}`),
    openConference: (nation: string) => send({ case: "openConference", value: { nation } }),
    opening: orders.pending("openConference").length > 0,
    demands,
    setDemands(next: DemandsDraft) {
      orders.forget();
      setDemands(next);
    },
    async demand(nation: string, provinces: readonly string[], money: bigint) {
      const value = { nation, provinces: [...provinces], money };
      if (await sendAndSee({ case: "setDemands", value })) {
        // What the player has changed since stays.
        setDemands((now) => (now === demands ? undefined : now));
      }
    },
    demanding: orders.pending("setDemands").length > 0,
    /** Answers the conference on the player's nation, with the revision that the player has seen. */
    answerConference: (accept: boolean, revision: number) =>
      send({ case: "answerConference", value: { accept, revision } }),
    answeringConference: orders.pending("answerConference").length > 0,
    resolution,
    setResolution(next: ResolutionDraft) {
      orders.forget();
      setResolution(next);
    },
    /** Proposes the draft to the next Congress, in place of what the player proposed before. */
    async proposeResolution() {
      const { kind, nation, province } = resolution;
      const value =
        kind === ResolutionKind.CLAIM
          ? { kind, nation: "", province }
          : { kind, nation, province: "" };
      if (await send({ case: "proposeResolution", value })) {
        setResolution((now) => (now === resolution ? NO_RESOLUTION : now));
      }
    },
    withdrawResolution: () => send({ case: "withdrawResolution", value: {} }),
    resolving:
      orders.pending("proposeResolution").length + orders.pending("withdrawResolution").length > 0,
    /** Votes in a Congress, by the number that the player has seen. */
    castVote: (session: number, favour: boolean) =>
      send({ case: "castVote", value: { session, favour } }),
    voting: orders.pending("castVote").length > 0,
    /** Sets what the player's nation pays a minor one in every hour, or ends that with 0. Ends once the view shows it. */
    subsidize: (nation: string, ducats: number) =>
      sendAndSee({ case: "subsidizeMinorNation", value: { nation, ducats } }),
    subsidizing: orders.pending("subsidizeMinorNation").length > 0,
    /** Proposes nothing but peace, which a minor nation accepts at once. */
    offerPeace: (nation: string) =>
      send({ case: "proposeTreaty", value: { nation, terms: [PEACE] } }),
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
      setPage("messages");
    },
    problem: messages.problem || orders.problem,
    forget() {
      messages.forget();
      orders.forget();
    },
  };
}

export type Diplomacy = ReturnType<typeof useDiplomacy>;
