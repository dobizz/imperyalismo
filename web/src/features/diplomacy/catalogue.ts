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
  /** The highest tribute of a vassal, in percent of its taxes. */
  tribute_percent_maximum: number;
  /** How long a nation must be a vassal before it can be annexed. */
  annexation_hours: number;
  relation_call_refused: number;
  reputation_call_refused: number;
  relation_call_honoured: number;
  reputation_call_honoured: number;
  /** The most characters of a chat message. */
  message_maximum: number;
}

/** The limits as the server sent them. Undefined until they have loaded. */
export type DiplomacyRules = Readonly<SentDiplomacy> | undefined;

/** The part of `GET /api/catalogue` about minor nations. */
export interface SentMinor {
  /** The favour at which a minor nation joins the nation that courts it best. */
  joins: number;
  /** How many ducats in an hour bring a point, and the most that a nation can pay. */
  subsidy_per_point: number;
  subsidy_maximum: number;
  /** How many ducats of goods traded with each other bring a point, at most one an hour. */
  trade_per_point: number;
  /** What an hour without either costs. */
  decay: number;
  /** What taking a province from another minor nation costs. */
  conquest: number;
  /** The least reputation of a nation that it joins. */
  reputation: number;
}

/** The numbers as the server sent them. Undefined until they have loaded. */
export type MinorRules = Readonly<SentMinor> | undefined;

/** The part of `GET /api/catalogue` about the Congress. */
export interface SentCongress {
  /** How many game years lie between two votes, and how many of them a vote lasts. */
  years: number;
  vote_years: number;
  /** With fewer nations than this there is no vote. */
  nations_minimum: number;
  /** How many votes a nation has at least. */
  votes_minimum: number;
  /** What is left of the cost of a province in a peace conference, once a claim to it is recognised. */
  claim_percent: number;
  /** What a condemnation changes the reputation by. */
  reputation_condemned: number;
}

/** The numbers as the server sent them. Undefined until they have loaded. */
export type CongressRules = Readonly<SentCongress> | undefined;

/** The part of `GET /api/catalogue` about war points and peace conferences. */
export interface SentConference {
  points_maximum: number;
  points_town: number;
  points_capital: number;
  /** How far ahead a nation must be to open a conference. */
  balance_minimum: number;
  hours: number;
  /** For how many hours nobody can open another after a refusal. */
  refused_hours: number;
  provinces_maximum: number;
  cost_province: number;
  cost_capital: number;
  /** What is left of the cost of a province that the nation holds, or had at the start. */
  cost_held_percent: number;
  /** In thousandths of a ducat. */
  money_per_point: number;
}

export interface ConferenceData {
  readonly rules: Readonly<SentConference>;
  readonly isCapital: (province: string) => boolean;
  /** Whether a nation has a province when a match starts. */
  readonly hadAtStart: (nation: string, province: string) => boolean;
}

/** Nothing if the server is older than the client and sends no numbers. */
export function newConferenceData(sent?: {
  conference?: SentConference;
  nations?: readonly { key: string; capital?: string; provinces?: readonly string[] }[];
}): ConferenceData | undefined {
  if (!sent?.conference) {
    return undefined;
  }
  const capitals = new Set(sent.nations?.map(({ capital }) => capital));
  const homes = new Map(sent.nations?.map(({ key, provinces }) => [key, new Set(provinces)]));
  return {
    rules: sent.conference,
    isCapital: (province) => capitals.has(province),
    hadAtStart: (nation, province) => homes.get(nation)?.has(province) ?? false,
  };
}
