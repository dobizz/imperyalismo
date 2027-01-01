/** An economy and a store for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import type { ChatOutcome } from "../../net/chat";
import {
  BuildingLimit,
  ChatResultCode,
  EconomySchema,
  FlowReason,
  HungerStage,
  type ProvinceEconomySchema,
  SolvencyStage,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import {
  afterAccepted,
  afterView,
  type CommandOutcome,
  type Intention,
  type MatchState,
  type MatchStore,
  type PreviewOutcome,
  type PreviewRequest,
} from "../../net/matchStore";
import { type Economy, fromSnapshot, type Market } from "../../net/view";
import type { SentCatalogue } from "./catalogue";

export const sentCatalogue: SentCatalogue = {
  goods: [
    { key: "grain", name: "Grain" },
    { key: "lumber", name: "Lumber" },
    { key: "paper", name: "Paper" },
    { key: "tea", name: "Tea", reference_price: 500 },
    { key: "silk", name: "Silk", reference_price: 1_000 },
    { key: "timber", name: "Timber", reference_price: 250 },
  ],
  provinces: [
    { key: "graz", name: "Graz" },
    { key: "vienna", name: "Vienna" },
  ],
  buildings: [
    {
      key: "grain_farm",
      name: "Grain farm",
      cost: [
        { good: "", amount: 80_000 },
        { good: "timber", amount: 5_000 },
      ],
      minutes: 20,
      upkeep: 50,
      work: [{ inputs: [], outputs: [{ good: "grain", amount: 5_000 }], labour: 2_000 }],
    },
    {
      key: "sawmill",
      name: "Sawmill",
      cost: [{ good: "", amount: 150_000 }],
      minutes: 30,
      upkeep: 100,
      work: [
        {
          inputs: [{ good: "timber", amount: 2_000 }],
          outputs: [{ good: "lumber", amount: 1_000 }],
          labour: 1_000,
        },
      ],
    },
    {
      key: "crop_farm",
      name: "Crop farm",
      cost: [{ good: "", amount: 100_000 }],
      minutes: 1,
      upkeep: 60,
      work: [
        { inputs: [], outputs: [{ good: "silk", amount: 1_000 }], labour: 2_000 },
        { inputs: [], outputs: [{ good: "tea", amount: 2_000 }], labour: 2_000 },
      ],
    },
  ],
  artisan_cost: [
    { good: "", amount: 20_000 },
    { good: "paper", amount: 1_000 },
  ],
  master_cost: [{ good: "", amount: 60_000 }],
  survey_cost: [{ good: "", amount: 100_000 }],
  survey_minutes: 30,
  capital_move_cost: [{ good: "", amount: 500_000 }],
  capital_move_minutes: 720,
};

type SentProvince = MessageInitShape<typeof ProvinceEconomySchema>;

export function province(changes: SentProvince = {}): SentProvince {
  return {
    province: "vienna",
    slots: 8,
    freeSlots: 7,
    laborers: 8_000n,
    hunger: HungerStage.FED,
    labour: 8_000n,
    labourUsed: 2_000n,
    canBuild: [
      { building: "sawmill" },
      { building: "grain_farm", goods: ["grain"] },
      { building: "crop_farm", goods: ["silk", "tea"] },
    ],
    buildings: [
      {
        building: "grain_farm",
        good: "grain",
        share: 1000,
        limit: BuildingLimit.NONE,
        made: [{ good: "grain", amount: 5_000n }],
      },
    ],
    ...changes,
  };
}

/** Makes the economy as it comes from the server. */
export function economy(changes: MessageInitShape<typeof EconomySchema> = {}): Economy {
  const normal: MessageInitShape<typeof EconomySchema> = {
    finances: {
      money: 1_000_000n,
      income: 60_000n,
      creditLimit: 500_000n,
      stage: SolvencyStage.SOLVENT,
    },
    stock: [
      { good: "grain", amount: 12_500n },
      { good: "timber", amount: 100_000n },
    ],
    flows: [
      { good: "", reason: FlowReason.TAXATION, gained: 4_000n },
      { good: "", reason: FlowReason.UPKEEP, lost: 500n },
      { good: "grain", reason: FlowReason.EXTRACTION, gained: 5_000n },
      { good: "grain", reason: FlowReason.CONSUMPTION, lost: 8_000n },
    ],
    provinces: [province()],
  };
  const sent = create(EconomySchema, { ...normal, ...changes } as typeof normal);
  return fromSnapshot(create(ViewSnapshotSchema, { economy: sent })).economy as Economy;
}

/** Stands in for the store: the test decides what the view is and what the server answers. */
export class FakeStore {
  sent: Intention[] = [];
  #state: MatchState = {
    connection: { phase: "live" },
    view: null,
    stale: false,
    pending: [],
    chat: null,
    report: null,
    over: null,
  };
  #listeners = new Set<() => void>();
  #answers: ((outcome: CommandOutcome) => void)[] = [];
  /** The tick of the newest view, or of a newer command that has run. */
  get #latest() {
    const { view, pending } = this.#state;
    return Math.max(view?.tick ?? 10, ...pending.map(({ shownAt = 0 }) => shownAt));
  }

  readonly subscribe = (listener: () => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };
  readonly getState = () => this.#state;

  /** Changes the state. Like the real store, it forgets the commands that the view shows, and all when it ends. */
  set(changes: Partial<MatchState>) {
    const { view, pending, connection } = { ...this.#state, ...changes };
    const left = connection.phase === "ended" ? [] : afterView(pending, view?.tick ?? 0);
    this.#state = { ...this.#state, ...changes, pending: left };
    for (const listener of this.#listeners) {
      listener();
    }
  }

  /** Shows a view, by default the first one that has all that the server accepted. */
  show(next: Economy | null, tick = this.#latest, market: Market | null = null) {
    const empty = fromSnapshot(create(ViewSnapshotSchema, { tick }));
    this.set({ view: { ...empty, economy: next, market } });
  }

  send(intention: Intention): Promise<CommandOutcome> {
    this.sent.push(intention);
    const { pending } = this.#state;
    this.set({ pending: [...pending, { id: String(this.sent.length), intention }] });
    return new Promise((resolve) => {
      this.#answers.push(resolve);
    });
  }

  /** Answers the oldest command. */
  answer(outcome: CommandOutcome = { status: "accepted", tick: 11 }) {
    const { pending, view } = this.#state;
    const oldest = pending.find(({ shownAt }) => shownAt === undefined);
    this.set({
      pending:
        oldest && outcome.status === "accepted"
          ? afterAccepted(pending, oldest.id, outcome.tick, view?.tick ?? 0)
          : pending.filter((one) => one !== oldest),
    });
    this.#answers.shift()?.(outcome);
  }

  /** What was said and muted: the recipient and the text, or the nation and whether it is muted. */
  talk: [string, string | boolean][] = [];
  #talkAnswers: ((outcome: ChatOutcome) => void)[] = [];

  #ask(...asked: [string, string | boolean]): Promise<ChatOutcome> {
    this.talk.push(asked);
    return new Promise((resolve) => {
      this.#talkAnswers.push(resolve);
    });
  }
  readonly say = (recipient: string, body: string) => this.#ask(recipient, body);
  readonly mute = (nation: string, muted: boolean) => this.#ask(nation, muted);

  /** Answers the oldest message or mute. */
  answerTalk(outcome: ChatOutcome = ChatResultCode.DONE) {
    this.#talkAnswers.shift()?.(outcome);
  }

  /** What previews of the standing orders were asked for. */
  looks: PreviewRequest[] = [];
  #lookAnswers: ((outcome: PreviewOutcome) => void)[] = [];

  preview(request: PreviewRequest): Promise<PreviewOutcome> {
    this.looks.push(request);
    return new Promise((resolve) => {
      this.#lookAnswers.push(resolve);
    });
  }

  /** Answers the oldest question for a preview. */
  answerLook(outcome: PreviewOutcome) {
    this.#lookAnswers.shift()?.(outcome);
  }

  get store(): MatchStore {
    return this as unknown as MatchStore;
  }
}
