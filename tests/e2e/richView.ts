import type { encodeMessage, SentSnapshot } from "../../web/src/game/testView";
import {
  ResolutionKind,
  ResolutionVerdict,
} from "../../web/src/net/gen/imperyalismo/v1/congress_pb";
import { ScoreBand } from "../../web/src/net/gen/imperyalismo/v1/score_pb";
import {
  AwayEvent,
  AwayImportance,
  AwayRuleKind,
  type BuildingLimit,
  Connection,
  DiplomaticCause,
  FlowReason,
  HungerStage,
  MinorFate,
  OfferSide,
  PactKind,
  RuleAnswer,
  RuleOutcome,
  SolvencyStage,
  SpyMission,
  SpyOutcome,
  Stance,
  SuitorRank,
  SupplyStage,
  TreatyTermKind,
  UnitBranch,
  WaitReason,
  WorkerLevel,
} from "../../web/src/net/gen/imperyalismo/v1/server_pb";
import { TreatySide } from "../../web/src/net/gen/imperyalismo/v1/treaty_pb";
import { HOME, isLand, snapshot } from "./playServer";

// A view in which every panel has something of everything to show, with keys of the real game data.

const MINE = "ming_china";
const [JAPAN, MALI, KOREA] = ["japan", "mali", "joseon_korea"] as const;
const { SENDER, OTHER } = TreatySide;

/** Provinces of the real game data, which the map of the tests gives to its hexes. */
export const PROVINCES = ["beijing", "nanjing", "guangzhou", "malacca"] as const;

const missing = [
  { good: "", amount: 12_000n },
  { good: "timber", amount: 5_000n },
];
const chances = [SpyMission.SCOUT, SpyMission.STEAL_TECHNOLOGY, SpyMission.SABOTAGE].map(
  (mission) => ({ mission, successPercent: 60, leastCapturePercent: 10 }),
);
const treatyTerms = [
  { case: "payment", value: { payer: SENDER, asset: { case: "money", value: 1_000n } } },
  {
    case: "payment",
    value: {
      ...{ payer: OTHER, afterHours: 2 },
      asset: { case: "good", value: { good: "silk", amount: 5_000n } },
    },
  },
  { case: "technology", value: { giver: SENDER, technology: "gunpowder" } },
  { case: "embassy", value: { hours: 24 } },
  { case: "tradeAgreement", value: { hours: 48 } },
  { case: "embargo", value: { sender: true, other: true, nation: MALI, hours: 24 } },
  {
    case: "subsidy",
    value: { payer: OTHER, asset: { case: "money", value: 9_000n }, everyHours: 1, times: 9 },
  },
  {
    case: "loan",
    value: {
      ...{ lender: OTHER, amount: 90_000n, repayment: 99_000n },
      ...{ everyHours: 5, instalments: 4 },
    },
  },
  { case: "nonAggressionPact", value: { hours: 24 } },
  { case: "defensivePact", value: { hours: 24 } },
  { case: "alliance", value: { hours: 24 } },
  { case: "peace", value: {} },
  { case: "vassalage", value: { vassal: OTHER, tributePercent: 10 } },
] as const;
const clauses = treatyTerms.map((term, i) => ({
  term: { term },
  done: i % 3 === 0,
  dueTick: i % 3 === 1 ? 36_000 : 0,
}));

const unit = (id: bigint, type: string, east: number, changes = {}) => ({
  ...{ id, type, column: HOME.column + east, row: HOME.row, owner: MINE },
  ...{ strength: 8, fullStrength: 10, morale: 70, stance: Stance.DEFENSIVE },
  ...{ supply: SupplyStage.RATIONS },
  ...changes,
});

type Rules = NonNullable<NonNullable<SentSnapshot["standingOrders"]>["rules"]>;
type Rule = NonNullable<Rules[number]["kind"]>;

export const richView = (): SentSnapshot =>
  snapshot(
    {
      tick: 20_000,
      nation: MINE,
      units: [
        unit(1n, "archers", 0),
        unit(2n, "pikemen", 0, { routed: true, supply: SupplyStage.STARVING, lacksGoods: true }),
        unit(3n, "bombards", -1, { supply: SupplyStage.SHORT }),
        { ...unit(4n, "archers", 2), owner: MALI, strength: 3, fullStrength: 0 },
      ],
      economy: {
        finances: {
          ...{ money: 1_000_000n, debt: 900_000n, income: 60_000n, creditLimit: 500_000n },
          ...{ stage: SolvencyStage.INSOLVENT, bankruptTick: 40_000 },
        },
        stock: ["grain", "timber", "lumber", "silk", "tools"].map((good, i) => ({
          good,
          amount: 1_000n * 7n ** BigInt(i),
        })),
        flows: Object.values(FlowReason)
          .filter((reason) => typeof reason === "number" && reason > 0)
          .flatMap((reason) => [
            { good: "", reason: reason as FlowReason, gained: 4_000n, lost: 500n },
            { good: "grain", reason: reason as FlowReason, gained: 1_000n, lost: 1_500n },
          ]),
        transport: { landUsed: 9_000n, land: 10_000n, seaUsed: 5_000n, sea: 5_000n },
        governance: {
          ...{ load: 132, capacity: 100, overextensionPercent: 32 },
          ...{ taxEfficiencyPercent: 80, armyUpkeepPercent: 116 },
        },
        unitTerms: ["archers", "musketeers", "galleons"].map((one, i) => ({
          ...{ unit: one, cost: missing, minutes: 9, people: 1_000n, strength: 11 },
          locked: i > 0,
        })),
        provinces: PROVINCES.slice(0, 3).map((province, i) => ({
          ...{ province, slots: 8, freeSlots: 5 - i, harbour: i > 0 },
          ...{ laborers: 8_000n, artisans: 2_000n, masters: 1_000n },
          ...{ labour: 11_000n, labourUsed: 9_000n, labourLostToHunger: 500n },
          ...{ labourLostToWants: 200n, unfed: i * 100, wanting: 50 },
          hunger: [HungerStage.FED, HungerStage.RIOTING, HungerStage.STARVING][i],
          connection: [Connection.CAPITAL, Connection.LAND, Connection.BLOCKADED][i],
          ...{ unrest: 40 * i, unrestPerHour: i - 1 },
          ...{ loadBase: 10, loadPopulation: 8, loadDistance: 3 * i, loadNew: 5, loadCulture: 5 },
          canBuild: [
            { building: "sawmill" },
            { building: "grain_farm", goods: ["grain"] },
            { building: "cash_crop_farm", goods: ["tea", "silk"] },
          ],
          buildings: [
            ...["grain_farm", "sawmill", "mine", "paper_mill", "ironworks", "road"].map(
              (building, at) => ({
                ...{ building, good: ["grain", "lumber", "iron_ore", "paper", "", ""][at] },
                ...{ share: 1000 - 150 * at, limit: (at + 1) as BuildingLimit, lacking: "timber" },
                made:
                  at < 4
                    ? [{ good: ["grain", "lumber", "iron_ore", "paper"][at], amount: 5_000n }]
                    : [],
              }),
            ),
          ],
          queue: [
            { id: 1, building: "sawmill", done: 10, needed: 30, paid: true },
            {
              ...{ id: 2, building: "cash_crop_farm", good: "tea", needed: 20 },
              ...{ wait: WaitReason.RESOURCES, missing },
            },
            { id: 3, building: "road", needed: 20, wait: WaitReason.TURN },
          ],
          recruitment: [
            { id: 1, unit: "archers", done: 1, needed: 9, paid: true },
            { id: 2, unit: "pikemen", needed: 9, wait: WaitReason.RESOURCES, missing },
          ],
          artisanTraining: { workers: 2, wait: WaitReason.RESOURCES, missing },
          masterTraining: { workers: 1 },
          survey: { finished: i === 0, done: 5, needed: 30 },
          deposits: [{ good: "iron_ore", column: 3, row: 4, underground: true, used: i === 0 }],
        })),
      },
      market: {
        offers: [
          ...["silk", "timber"].flatMap((good, i) =>
            [JAPAN, MALI].flatMap((nation, j) => [
              {
                ...{ id: BigInt(1 + 4 * i + 2 * j), nation, side: OfferSide.SELL },
                ...{ good, quantity: 20_000n, price: 3_000n },
              },
              {
                ...{ id: BigInt(2 + 4 * i + 2 * j), nation, side: OfferSide.BUY },
                ...{ good, quantity: 1_000n, price: 1_001n },
              },
            ]),
          ),
        ],
        ownOffers: [
          { id: 20n, side: OfferSide.SELL, good: "timber", quantity: 10_000n, price: 2_500n },
          {
            ...{ id: 21n, side: OfferSide.BUY, good: "silk" },
            ...{ quantity: 4_000n, price: 2_000n, partners: [MALI] },
          },
        ],
        cargo: [{ good: "silk", amount: 3_000n, partner: JAPAN, arrivalTick: 21_000 }],
        partners: [
          { nation: JAPAN, tariff: 5, tariffAbroad: 10 },
          { nation: MALI, tariff: 20, tariffAbroad: 25, embargo: true, embargoChangeTick: 90_000 },
          { nation: KOREA, tariff: 10, tariffAbroad: 10, embargoAbroad: true },
        ],
        prices: Array.from({ length: 6 }, (_, i) => ({
          ...{ good: "silk", hourTick: 18_000 * (i % 2), price: 2_000n + BigInt(i) * 100n },
          quantity: 4_000n,
        })).slice(0, 2),
        raids: [
          { number: 1, tick: 9_000, good: "silk", amount: 3_000n, lost: true, raider: MALI },
          { number: 2, tick: 9_500, good: "timber", amount: 3_000n, raider: MALI },
        ],
      },
      technology: {
        ...{ known: ["pottery", "gunpowder", "weaving"], needed: 200 },
        queue: [
          { technology: "matchlock_musket", done: 50 },
          {
            ...{ technology: "printing_press", moneyLeft: 9_000n, paperLeft: 2_000n },
            wait: WaitReason.RESOURCES,
          },
        ],
        unknown: ["matchlock_musket", "printing_press", "flying_shuttle", "seed_drill"].map(
          (technology, i) => ({
            ...{ technology, money: 100_000n, paper: 16_000n, discountPercent: 10 * i },
          }),
        ),
      },
      espionage: {
        ...{ recruitPrice: 200_000n, mostSpies: 4 },
        missions: chances.map(({ mission }) => ({ mission, price: 50_000n, minutes: 30 })),
        spies: [
          { id: 1, skill: 1, chances },
          {
            ...{ id: 2, skill: 3, mission: SpyMission.SCOUT, nation: JAPAN },
            ...{ province: PROVINCES[3], endTick: 30_000, chances },
          },
          { id: 3, skill: 2, mission: SpyMission.COUNTER_SPY, chances },
        ],
        reports: [
          [SpyOutcome.SUCCESS, SpyMission.SCOUT],
          [SpyOutcome.FAILURE, SpyMission.SABOTAGE],
          [SpyOutcome.FOUND_NOTHING, SpyMission.STEAL_TECHNOLOGY],
          [SpyOutcome.CAUGHT, SpyMission.STEAL_TECHNOLOGY],
        ].map(([outcome, mission], i) => ({
          ...{ number: i + 1, tick: 9_000, nation: JAPAN, spy: i === 3 ? 0 : 1, captured: i === 1 },
          ...{ province: PROVINCES[3], untilTick: 90_000 },
          ...{ outcome: outcome as SpyOutcome, mission: mission as SpyMission },
        })),
      },
      embassies: [
        {
          ...{ nation: JAPAN, tick: 18_000, provinces: 9, population: 80_000n, money: 900_000n },
          ...{ income: 50_000n, soldiers: 12, warships: 1 },
        },
      ],
      relations: [
        { nation: MINE, reputation: 70 },
        {
          ...{ nation: MALI, relation: -125, reputation: 50 },
          causes: [
            { cause: DiplomaticCause.WAR_DECLARED, points: -100 },
            { cause: DiplomaticCause.EMBARGO, points: -25 },
          ],
          reputationCauses: [{ cause: DiplomaticCause.TREATY_BROKEN, points: -20 }],
        },
        {
          ...{ nation: JAPAN, relation: 40, reputation: 72 },
          causes: [{ cause: DiplomaticCause.ALLIANCE, points: 40 }],
        },
        { nation: KOREA, relation: 5, reputation: 90 },
      ],
      treaties: {
        treaties: [
          { nation: JAPAN, number: 1, signed: true, breakable: true, clauses },
          { nation: JAPAN, number: 2, lapseTick: 60_000, clauses: clauses.slice(0, 3) },
          {
            nation: KOREA,
            number: 1,
            proposed: true,
            lapseTick: 60_000,
            clauses: clauses.slice(3),
          },
        ],
      },
      contracts: [
        {
          ...{ nation: JAPAN, number: 1, term: 6, good: "", left: 9_000n, instalments: 3 },
          dueTick: 30_000,
        },
        {
          ...{ nation: JAPAN, number: 1, term: 7, loan: true, pays: true, left: 90_000n },
          ...{ instalments: 2, defaulted: true },
        },
      ],
      obligations: {
        pacts: [
          { nation: JAPAN, kind: PactKind.ALLIANCE, noticeTicks: 216_000, untilTick: 900_000 },
        ],
        notices: [{ nation: KOREA, given: true, startTick: 90_000 }],
        calls: [
          { nation: JAPAN, enemy: KOREA, received: true, untilTick: 90_000, binding: true },
          { nation: JAPAN, enemy: MALI, untilTick: 90_000 },
        ],
      },
      warfare: {
        wars: [
          { aggressor: MALI, defender: MINE, sinceTick: 9_000, withCause: true },
          { aggressor: JAPAN, defender: MALI, sinceTick: 9_000 },
        ],
        ...{ truces: [{ nation: KOREA, untilTick: 90_000 }], causes: [KOREA] },
      },
      peaceTalks: {
        points: [{ nation: MALI, own: 40, other: 25, openTick: 0 }],
        conferences: [
          {
            ...{ nation: MALI, endTick: 90_000, revision: 1 },
            parties: [
              {
                ...{ nation: MINE, money: 50_000n, moneyCost: 1, moneyGranted: true },
                provinces: [{ province: PROVINCES[3], cost: 20, granted: true }],
              },
              { nation: MALI, provinces: [{ province: PROVINCES[1], cost: 20 }] },
            ],
          },
        ],
      },
      occupations: [
        { province: PROVINCES[3], nation: MALI, occupying: true, transferTick: 90_000 },
        { province: PROVINCES[2], nation: MALI, transferTick: 90_000 },
      ],
      sieges: [
        { province: PROVINCES[1], besieger: MALI, progress: 300, needed: 600, pace: 1 },
        { province: PROVINCES[3], besieger: MINE, progress: 100, needed: 600 },
      ],
      blockades: { blockades: [{ province: PROVINCES[2], blockader: MALI }] },
      minorNations: [
        {
          ...{ nation: "scotland", courted: true, favour: 40, change: 2, subsidy: 150 },
          rank: SuitorRank.AHEAD,
        },
        {
          nation: "brunei",
          courted: true,
          favour: 3,
          change: -1,
          unpaid: true,
          rank: SuitorRank.BEHIND,
        },
        { nation: "benin", fate: MinorFate.JOINED_OTHER },
      ],
      vassalages: {
        vassals: [{ nation: KOREA, overlord: MINE, sinceTick: 1, annexableTick: 90_000 }],
        annexed: [{ nation: "austria", by: "hungary", tick: 9_000, vassalSinceTick: 1 }],
      },
      eliminated: [],
      congress: {
        ...{ session: 2, voteTick: 10_000, decideTick: 90_000, mayVote: true, silentFavour: true },
        motion: { kind: ResolutionKind.EMBARGO, proposer: JAPAN, nation: MALI },
        proposals: [
          { kind: ResolutionKind.CLAIM, proposer: JAPAN, nation: MINE, province: PROVINCES[0] },
          { kind: ResolutionKind.CONDEMNATION, proposer: MINE, nation: MALI },
        ],
        delegates: [
          { nation: MINE, votes: 7, wins: 1 },
          { nation: JAPAN, votes: 7 },
          { nation: MALI, votes: 5 },
        ],
        last: {
          ...{ session: 1, verdict: ResolutionVerdict.ADOPTED, tick: 9_000 },
          resolution: { kind: ResolutionKind.EMBARGO, proposer: JAPAN, nation: MALI },
          votes: [
            { nation: MINE, votes: 7, favour: true },
            { nation: MALI, votes: 5 },
          ],
        },
        inForce: { kind: ResolutionKind.EMBARGO, proposer: JAPAN, nation: MALI },
        untilTick: 900_000,
        claims: [{ province: PROVINCES[3], nation: MALI }],
      },
      scoreboard: {
        tick: 18_000,
        nations: [MINE, JAPAN, MALI].map((nation, i) => ({
          nation,
          economy: (i + 1) as ScoreBand,
          diplomacy: (i + 3) as ScoreBand,
          military: ScoreBand.AVERAGE,
        })),
        seasons: [
          {
            number: 1,
            tick: 9_000,
            places: [MINE, JAPAN].map((nation, i) => ({ nation, place: i + 1 })),
          },
        ],
      },
      standingOrders: {
        reserves: [
          { good: "", amount: 50_000n },
          { good: "grain", amount: 500_000n },
        ],
        rules: (
          [
            {
              case: "trainWorkers",
              value: { province: PROVINCES[0], level: WorkerLevel.ARTISAN, count: 5 },
            },
            {
              case: "buy",
              value: { good: "grain", quantity: 200_000n, price: 5_000n, stock: 500_000n },
            },
            {
              case: "sell",
              value: { good: "silk", quantity: 9_000n, price: 5_000n, stock: 5_000n },
            },
            {
              case: "build",
              value: {
                province: PROVINCES[1],
                steps: [
                  { building: "sawmill", count: 2 },
                  { building: "road", count: 1 },
                ],
              },
            },
            {
              case: "recruit",
              value: { place: { case: "borders", value: true }, unit: "archers", count: 2 },
            },
            {
              case: "stance",
              value: {
                scope: { units: { case: "branch", value: UnitBranch.LAND } },
                stance: Stance.HOLD,
              },
            },
            {
              case: "fallBack",
              value: {
                scope: { units: { case: "province", value: PROVINCES[0] } },
                strengthPercent: 30,
              },
            },
            {
              case: "answerProposals",
              value: {
                ...{ nation: JAPAN, answer: RuleAnswer.ACCEPT, relation: 20 },
                terms: [TreatyTermKind.EMBASSY, TreatyTermKind.PEACE],
              },
            },
            {
              case: "answerCalls",
              value: { answer: RuleAnswer.REFUSE, relation: -20, attacked: true },
            },
          ] satisfies Rule[]
        ).map((kind, i) => ({
          ...{ rule: i + 1, on: i !== 2, kind, sinceTick: 9_000 },
          outcome: (i + 1) as RuleOutcome,
        })),
      },
      historicalEvents: {
        questions: [
          {
            ...{ event: "portuguese_voyages_to_india", askedTick: 1, deadlineTick: 90_000 },
            ...{ choices: ["send_warships", "trade_in_peace"], defaultChoice: "send_warships" },
          },
        ],
        happened: [{ event: "fall_of_malacca", tick: 9_000 }],
      },
    },
    undefined,
    (place) => {
      const at = Math.abs(place.column - HOME.column + 8) >> 2;
      const mine = place.column <= HOME.column + 1;
      return {
        province: PROVINCES[at % PROVINCES.length] as string,
        ...(isLand(place) && { owner: mine ? MINE : MALI }),
      };
    },
  );

/** What the player may read of the chat. */
export const richChat = (body: string): Parameters<typeof encodeMessage>[0] => ({
  case: "chatHistory",
  value: {
    messages: [JAPAN, MALI, MINE].map((sender, i) => ({
      ...{ sender, recipient: i === 0 ? MINE : "", body, sentAt: 1_790_000_000n + BigInt(i) },
    })),
    muted: [MALI],
  },
});

const HOUR = 18_000;
const { CRITICAL, IMPORTANT, NORMAL, MINOR } = AwayImportance;
const importances = [CRITICAL, IMPORTANT, NORMAL, MINOR];

/** A report with some of the events, and the rest of them as numbers. */
export const richReport = (from = 1, lines = 12): Parameters<typeof encodeMessage>[0] => {
  const events = Object.values(AwayEvent).filter(
    (event): event is AwayEvent => typeof event === "number" && event > 0,
  );
  return {
    case: "awayReport",
    value: {
      ...{ toTick: 12 * HOUR, others: 17 },
      lines: events.slice(from - 1, from - 1 + lines).map((event, i) => ({
        ...{ event, importance: importances[Math.floor(i / 4)], times: 3, subjectCount: 2 },
        ...{ lastTick: 10 * HOUR, going: i % 2 === 0, lastedTicks: 7 * HOUR },
        ...{ rule: 4, ruleKind: AwayRuleKind.BUILD, outcome: RuleOutcome.NO_SITE },
        ...{ mission: SpyMission.SCOUT, spyOutcome: SpyOutcome.SUCCESS },
        ...{ level: WorkerLevel.ARTISAN, resolution: ResolutionKind.EMBARGO },
        subjects: [
          {
            ...{ nation: JAPAN, enemy: MALI, province: PROVINCES[0], thing: "gunpowder" },
            ...{ times: 2, amount: 5_000n },
          },
          { nation: MALI, enemy: JAPAN, province: PROVINCES[1], thing: "pottery", times: 1 },
        ],
      })),
      rest: events.map((event) => ({ event, times: event % 5 })),
    },
  };
};
