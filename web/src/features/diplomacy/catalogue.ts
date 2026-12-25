/** The part of `GET /api/catalogue` about relations and treaties, for display. */
export interface SentDiplomacy {
  relation_minimum: number;
  relation_maximum: number;
  reputation_start: number;
  reputation_maximum: number;
  /** For how many hours a proposal stays open. */
  proposal_hours: number;
  proposals_maximum: number;
  pair_maximum: number;
  terms_maximum: number;
  payment_hours_maximum: number;
  agreement_hours_minimum: number;
  agreement_hours_maximum: number;
  schedule_interval_hours_maximum: number;
  schedule_instalments_maximum: number;
  schedule_hours_maximum: number;
  loan_repayment_percent_maximum: number;
  loans_maximum: number;
  late_hours: number;
  truce_hours: number;
  relation_call_refused: number;
  reputation_call_refused: number;
  relation_call_honoured: number;
  reputation_call_honoured: number;
  /** The most characters of a chat message. */
  message_maximum: number;
}

/** The limits as the server sent them. Undefined until they have loaded. */
export type DiplomacyRules = Readonly<SentDiplomacy> | undefined;
