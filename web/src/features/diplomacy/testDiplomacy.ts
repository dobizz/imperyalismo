/** Relations and treaties for tests. The player's nation is Ming. */
import { create, type DescMessage, type MessageInitShape } from "@bufbuild/protobuf";
import {
  DiplomaticCause,
  type RelationSchema,
  type TreatySchema,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import {
  TreatySide,
  type TreatyTerm,
  TreatyTermSchema,
} from "../../net/gen/imperyalismo/v1/treaty_pb";
import { fromSnapshot, type View } from "../../net/view";
import type { SentCatalogue } from "../economy/catalogue";
import { economy } from "../economy/testEconomy";
import { sentMilitary } from "../military/testMilitary";
import type { SentConference, SentCongress, SentDiplomacy, SentMinor } from "./catalogue";

export const { SENDER, OTHER } = TreatySide;

export const rules: SentDiplomacy = {
  ...{
    relation_minimum: -200,
    relation_maximum: 200,
    reputation_start: 70,
    reputation_maximum: 100,
  },
  ...{ proposal_hours: 24, proposals_maximum: 10, pair_maximum: 10, terms_maximum: 3 },
  ...{ payment_hours_maximum: 168, agreement_hours_minimum: 24, agreement_hours_maximum: 720 },
  ...{ schedule_interval_hours_maximum: 168, schedule_instalments_maximum: 48 },
  ...{ schedule_hours_maximum: 720, loan_repayment_percent_maximum: 200, loans_maximum: 5 },
  ...{ tribute_percent_maximum: 30, annexation_hours: 72 },
  ...{ late_hours: 24, truce_hours: 48, relation_call_refused: -50, reputation_call_refused: -15 },
  ...{ relation_call_honoured: 30, reputation_call_honoured: 5, message_maximum: 20 },
};

export const sentConference: SentConference = {
  ...{ points_maximum: 100, points_town: 10, points_capital: 30, balance_minimum: 10 },
  ...{ hours: 24, refused_hours: 24, provinces_maximum: 2, cost_province: 20, cost_capital: 60 },
  ...{ cost_held_percent: 50, money_per_point: 100_000 },
};

export const sentCongress: SentCongress = {
  ...{ years: 25, vote_years: 15, nations_minimum: 3, votes_minimum: 10 },
  ...{ claim_percent: 25, reputation_condemned: -20 },
};

export const sentMinor: SentMinor = {
  ...{ joins: 100, subsidy_per_point: 50, subsidy_maximum: 200, trade_per_point: 100 },
  ...{ decay: 1, conquest: 20, reputation: 40 },
};

const tech = { branch: "industry", effects: [], points: 100 };
export const sentDiplomacy: SentCatalogue = {
  ...sentMilitary,
  diplomacy: rules,
  minor: sentMinor,
  techs: [
    { ...tech, key: "paper", name: "Paper", year: 1400, needs: [] },
    { ...tech, key: "printing", name: "Printing", year: 1450, needs: ["paper"] },
    { ...tech, key: "press", name: "Press", year: 1500, needs: ["printing"] },
  ],
};

/** A message as a plain object, without the type name of one that is made. */
export type Plain<Desc extends DescMessage> = Exclude<
  MessageInitShape<Desc>,
  { $typeName: string }
>;
export type Sent = Plain<typeof ViewSnapshotSchema>;

type SentTerm = NonNullable<MessageInitShape<typeof TreatyTermSchema>["term"]>;
export const term = (value: SentTerm): TreatyTerm => create(TreatyTermSchema, { term: value });

export const ducats = (payer: TreatySide, value: bigint, afterHours = 0): SentTerm => ({
  case: "payment",
  value: { payer, asset: { case: "money", value }, afterHours },
});
export const goods = (
  payer: TreatySide,
  good: string,
  amount: bigint,
  afterHours = 0,
): SentTerm => ({
  case: "payment",
  value: { payer, asset: { case: "good", value: { good, amount } }, afterHours },
});

type SentTreaty = Plain<typeof TreatySchema>;
/** A proposal that Mali has made, unless the changes say otherwise. */
export const paper = (terms: SentTerm[], changes: SentTreaty = {}): SentTreaty => ({
  ...{ nation: "mali", number: 1, lapseTick: 18_000 },
  clauses: terms.map((value) => ({ term: { term: value } })),
  ...changes,
});

const relations: Plain<typeof RelationSchema>[] = [
  { nation: "ming", reputation: 70 },
  {
    ...{ nation: "mali", relation: 25, reputation: 50 },
    causes: [{ cause: DiplomaticCause.TRADE_AGREEMENT, points: 25 }],
    reputationCauses: [{ cause: DiplomaticCause.TREATY_BROKEN, points: -20 }],
  },
  { nation: "japan", reputation: 72 },
];

/** The view of Ming, which knows paper. */
export function diplomaticView(changes: Sent = {}): View {
  const view = fromSnapshot(
    create(ViewSnapshotSchema, {
      ...{ tick: 300, nation: "ming", relations },
      technology: { known: ["paper"] },
      ...changes,
    }),
  );
  return { ...view, economy: economy() };
}
